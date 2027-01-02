package textfx

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// plan works out what to do for each row.
func (r *Renderer) plan(l *layout, effects []Effect, scale float32) *plan {
	p := &plan{layout: l, scale: scale}
	effects = withFill(effects)
	filled, open := false, false
	for i, e := range effects {
		var s step
		face := onFace(e)
		if face != open {
			if face {
				s = p.openFace
			} else {
				s = p.joinFace
			}
			p.steps = append(p.steps, s)
			open = face
		}
		switch e := e.(type) {
		case Fill:
			s = p.fill(r, e)
			filled = true
		case Outline:
			s = p.outline(e, effects[i+1:], filled)
		case Shadow:
			s = p.shadow(r, e, filled)
		case Glow:
			s = p.glow(r, e, filled)
		case Bevel:
			s = p.bevel(r, e)
		case Extrude:
			s = p.extrude(r, e, lightOf(effects), effects[i+1:], filled)
		case Pattern:
			s = p.pattern(r, e)
		case Shine:
			s = p.shine(r, e)
		case Dissolve:
			s = p.dissolve(r, e)
		case Glitch:
			s = p.glitch(e)
		case Reflection:
			s = p.reflection(e, len(p.steps))
		case Func:
			r.field.addSlopes(r, true)
			r.field.steep = true
			s = p.custom(e)
		default:
			if s = p.alive(r, e, filled); s == nil {
				continue
			}
		}
		p.steps = append(p.steps, s)
	}
	if open {
		p.steps = append(p.steps, p.joinFace)
	}
	return p
}

// alive plans the effects that fill the letters, the air around them, or all.
func (p *plan) alive(r *Renderer, e Effect, filled bool) step {
	switch e := e.(type) {
	case Trace:
		return p.trace(r, e)
	case Wipe:
		return p.wipe(r, e)
	case Liquid:
		return p.liquid(r, e)
	case Particles:
		return p.particles(r, e)
	case Veil:
		return p.veil(r, e)
	case Flame:
		return p.flame(r, e, filled)
	case Lightning:
		return p.lightning(r, e)
	case Echo:
		return p.echo(r, e)
	case Pixelate:
		return p.pixelate(r, e)
	}
	return nil
}

// onFace reports whether an effect paints on the letters and nowhere else.
func onFace(e Effect) bool {
	switch e := e.(type) {
	case Fill, Pattern, Shine, Bevel, Wipe, Liquid:
		return true
	case Particles:
		return e.Inner
	case Outline:
		return e.Offset+e.Width <= 0
	case Shadow:
		return e.Inner
	case Glow:
		return e.Inner
	}
	return false
}

// behind reports whether an effect goes behind a text that has no [Fill].
func behind(e Effect) bool {
	switch e := e.(type) {
	case Outline:
		return e.Offset >= 0
	case Shadow:
		return !e.Inner
	case Glow:
		return !e.Inner
	case Extrude, Flame:
		return true
	}
	return false
}

// withFill returns the effects that paint, in order, with one that fills the
// letters.
func withFill(effects []Effect) []Effect {
	out := make([]Effect, 0, len(effects)+1)
	at, found := -1, false
	for _, e := range effects {
		switch e.(type) {
		case Move, Reveal, Rough:
			continue
		case Fill:
			found = true
		}
		if at < 0 && !behind(e) {
			at = len(out)
		}
		out = append(out, e)
	}
	if found {
		return out
	}
	if at < 0 {
		at = len(out)
	}
	out = append(out, nil)
	copy(out[at+1:], out[at:])
	out[at] = Fill{}
	return out
}

// lightOf returns where the light for the sides of the letters comes from.
func lightOf(effects []Effect) float32 {
	for _, e := range effects {
		if b, ok := e.(Bevel); ok {
			return b.Light
		}
	}
	return -90
}

// openFace begins a surface on which nothing is painted yet.
func (p *plan) openFace(c *canvas, y int) {
	for _, s := range p.field.spans[y] {
		for x := s.from; x < s.to; x++ {
			c.face[x] = surface{under: pixel{1, 1, 1, 1}}
		}
	}
}

// joinFace puts the surface of the letters on the row, with their edges.
func (p *plan) joinFace(c *canvas, y int) {
	f := p.field
	cover, near := f.cover[y*f.w:(y+1)*f.w], f.near[y*f.w:(y+1)*f.w]
	for _, s := range f.spans[y] {
		for x := s.from; x < s.to; x++ {
			a := cover[x]
			if a == 0 {
				continue
			}
			if f.alpha != nil {
				a *= f.alpha[near[x]]
			}
			if f.bright != nil {
				c.face[x].light(&pixel{1, 1, 1, 1}, f.bright[near[x]])
			}
			c.face[x].join(&c.row[x], a)
		}
	}
}

// faceShader prepares a paint for the inside of the letters.
func (p *plan) faceShader(r *Renderer, paint Paint) shader {
	s := p.shader(paint, true)
	if !s.solid && s.kind == Contour {
		s.deep = r.depths()
	}
	return s
}

func (p *plan) fill(r *Renderer, e Fill) step {
	f, s := p.field, p.faceShader(r, e.Paint)
	return func(c *canvas, y int) {
		for _, sp := range f.spans[y] {
			face, way := c.face[sp.from:sp.to], c.way[sp.from:sp.to]
			if s.solid && s.opaque {
				for x := range face {
					face[x] = surface{color: s.color}
				}
				continue
			}
			s.ways(way, f, sp.from, y, 0, 0, s.inwards(y))
			for x := range face {
				face[x].over(s.color4(way[x]), 1)
			}
		}
	}
}

// color4 returns the color at a place, which a solid paint ignores.
func (s *shader) color4(way float32) *pixel {
	if s.solid {
		return &s.color
	}
	return s.at(way)
}

// band is how much of a pixel is on the inner side of an edge that is d pixels
// away from its middle, with a blur of soft pixels.
func band(d, soft float32) float32 {
	if soft <= 0 {
		return min(max(d+0.5, 0), 1)
	}
	return smooth(d/(2*soft+1) + 0.5)
}

const everywhere = 1e6

// joined returns where a band from lo to hi begins and ends. after are the
// effects that come later: where one of them joins this band without a gap,
// the band goes on below it, so that nothing shines through between the two.
func (p *plan) joined(lo, hi float32, after []Effect) (start, end float32) {
	const join = 1.5
	start, end = lo, hi
	for _, a := range after {
		from, to := float32(0), float32(0)
		switch a := a.(type) {
		case Fill:
			from, to = -everywhere, 0
		case Outline:
			if a.Soft == 0 {
				from, to = a.Offset*p.scale, (a.Offset+a.Width)*p.scale
			}
		}
		if from == to || !opaque(paintOf(a), p.color) {
			continue
		}
		if from <= lo-join && to >= lo-0.01 {
			start = min(start, lo-join)
		}
		if from <= hi+0.01 && to >= hi+join {
			end = max(end, hi+join)
		}
	}
	return start, end
}

// outline paints a band. after are the effects that come later.
func (p *plan) outline(e Outline, after []Effect, filled bool) step {
	lo, hi, soft := e.Offset*p.scale, (e.Offset+e.Width)*p.scale, e.Soft*p.scale
	face := onFace(e)
	start, end := lo, hi
	switch {
	case face && hi > -0.01:
		end = everywhere
	case !face && soft == 0:
		start, end = p.joined(lo, hi, after)
	}
	// The coverage of the letters says better than the distance where a band
	// right at their edge begins.
	atEdge := soft == 0 && abs(lo) < 0.01 && start == lo
	f, s := p.field, p.shader(e.Paint, true)
	by := 1 / max(hi-lo, 1e-3)
	return func(c *canvas, y int) {
		dist, cover := f.dist[y*f.w:(y+1)*f.w], f.cover[y*f.w:(y+1)*f.w]
		f.bandRow(c.cover, y, start, end, soft, atEdge)
		f.alphaRow(y, c.cover)
		s.ways(c.way, f, 0, y, 0, 0, func(x int) float32 {
			if hi <= 0 {
				return (dist[x] + hi) * by
			}
			return (-dist[x] - lo) * by
		})
		if face {
			for x, a := range c.cover {
				if a > 0 {
					c.face[x].over(s.color4(c.way[x]), a)
				}
			}
			return
		}
		for x, a := range c.cover {
			switch {
			case a <= 0:
			case atEdge || filled && lo > -0.01:
				c.row[x].beside(s.color4(c.way[x]), a, cover[x])
			default:
				c.row[x].over(s.color4(c.way[x]), a)
			}
		}
	}
}

// bandRow writes how much of each pixel is in a band from start to end outside
// of the letters. If it is atEdge, only the outer side counts.
func (f *field) bandRow(out []float32, y int, start, end, soft float32, atEdge bool) {
	dist, near := f.dist[y*f.w:(y+1)*f.w], f.near[y*f.w:(y+1)*f.w]
	for x, d := range dist {
		spread := soft
		if f.blur != nil {
			spread += f.blur[near[x]]
		}
		a := float32(0)
		if -d < end+spread+1 && -d > start-spread-1 {
			a = f.band(end+d, spread)
			if !atEdge {
				a = max(a-f.band(start+d, spread), 0)
			}
		}
		out[x] = a
	}
}

func whole(v float32) float32 { return float32(floor(v + 0.5)) }

// wholeLengths returns effects for hard pixels: lines and sides that are one
// pixel thick or several, and still touch where they did.
func wholeLengths(effects []Effect, scale float32) []Effect {
	out := slices.Clone(effects)
	for i, e := range out {
		switch e := e.(type) {
		case Outline:
			if e.Soft > 0 || e.Width <= 0 {
				continue
			}
			lo, hi := whole(e.Offset*scale), whole((e.Offset+e.Width)*scale)
			if e.Offset < 0 && e.Offset+e.Width <= 0 {
				lo = min(lo, hi-1)
			} else {
				hi = max(hi, lo+1)
			}
			e.Offset, e.Width = lo/scale, (hi-lo)/scale
			out[i] = e
		case Extrude:
			if e.Spread > 0 {
				e.Spread = max(whole(e.Spread*scale), 1) / scale
			}
			if e.Depth > 0 {
				e.Depth = max(whole(e.Depth*scale), 1) / scale
			}
			out[i] = e
		}
	}
	return out
}

func opaque(p Paint, text widget.Color) bool {
	if len(p.Colors) == 0 {
		return text.A > 0.999
	}
	for _, c := range p.Colors {
		if !(c.A > 0.999) {
			return false
		}
	}
	return true
}

// shape writes the coverage of the letters, made larger and with a blur, to
// the data of b. Letters that fade do so in it, unless it is for something in
// them, which fades with them.
func (r *Renderer) shape(b *blurred, spread, sigma float32, inner bool) {
	f := r.field
	source := f.cover
	fades := f.alpha != nil && !inner
	if spread != 0 || fades {
		source = r.floats(f.w * f.h)
		defer r.free(source)
		parallel(f.h, rowGrain(f.w), func(from, to int) {
			for j := from; j < to; j++ {
				row := source[j*f.w : (j+1)*f.w]
				if spread == 0 {
					copy(row, f.cover[j*f.w:])
				} else {
					for i, d := range f.dist[j*f.w : (j+1)*f.w] {
						row[i] = f.band(d+spread, 0)
					}
				}
				if fades {
					f.alphaRow(j, row)
				}
			}
		})
	}
	b.fill(r, source, f.w, f.h, sigma)
}

func (p *plan) shadow(r *Renderer, e Shadow, filled bool) step {
	f, s := p.field, p.shader(e.Paint, false)
	x, y := e.X*p.scale, e.Y*p.scale
	spread, sigma := e.Spread*p.scale, e.Blur*p.scale/2
	if f.hard {
		x, y = whole(x), whole(y)
	}
	kind := shadowLayer
	if e.Inner {
		spread, kind = -spread, innerShadowLayer
	}
	b := newBlurred(f.w, f.h, sigma)
	// Without its offset, which may change all the time.
	b.data = r.layer(layerKey{kind: kind, a: [2]float32{spread, sigma}}, b.w*b.h,
		func(data []float32) { b.data = data; r.shape(&b, spread, sigma, e.Inner) })
	return func(c *canvas, row int) {
		shape := c.cover
		if e.Inner {
			for _, sp := range f.spans[row] {
				b.row(shape[sp.from:sp.to], float32(sp.from)-x, float32(row)-y)
				way := c.way[sp.from:sp.to]
				s.ways(way, f, sp.from, row, 0, 0, func(i int) float32 { return shape[i] })
				for i := range way {
					j := sp.from + i
					c.face[j].over(s.color4(way[i]), 1-min(shape[j], 1))
				}
			}
			return
		}
		b.row(shape, -x, float32(row)-y)
		s.ways(c.way, f, 0, row, x, y, func(i int) float32 { return 1 - shape[i] })
		p.around(c, row, shape, &s, filled)
	}
}

// around paints a row of something that goes behind the letters. After a fill
// it leaves the letters free.
func (p *plan) around(c *canvas, y int, shape []float32, s *shader, filled bool) {
	letters := p.field.cover[y*p.field.w : (y+1)*p.field.w]
	for x, a := range shape {
		switch {
		case a <= 0:
		case filled && letters[x] >= 1:
		case filled:
			c.row[x].beside(s.color4(c.way[x]), min(a, 1), letters[x])
		default:
			c.row[x].over(s.color4(c.way[x]), min(a, 1))
		}
	}
}

// Light of a glow, by how far it reaches. The wide part is what is left of
// bright light in a lens, and the core is the air next to the lamp.
const (
	coreLight, coreSize = 0.5, 0.05
	nearLight, nearSize = 0.45, 1.0 / 9
	farLight, farSize   = 0.6, 1.0 / blurReach
	fullLight           = coreLight + nearLight + farLight
)

// shineAround fills data with the light around the letters, or in them.
func (r *Renderer) shineAround(data []float32, size, stroke float32, inner bool) {
	f := r.field
	blur := func(sigma float32) blurred {
		b := newBlurred(f.w, f.h, sigma)
		b.data = r.floats(b.w * b.h)
		r.shape(&b, 0, sigma, inner)
		return b
	}
	near, far := blur(size*nearSize), blur(size*farSize)
	defer r.free(near.data)
	defer r.free(far.data)
	// A thin stroke gives less light to a wide blur. Give it back, or else a
	// glow would get weaker as it gets larger.
	gain := func(sigma float32) float32 {
		peak := math.Erf(float64(stroke) / (2 * math.Sqrt2 * math.Max(float64(sigma), 0.1)))
		return float32(1 / math.Pow(math.Max(peak, 0.02), 0.85))
	}
	nearGain, farGain := nearLight*gain(size*nearSize), farLight*gain(size*farSize)
	fade := 1 / (size*coreSize + 0.5)
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		wide := make([]float32, f.w)
		for y := from; y < to; y++ {
			out, dist := data[y*f.w:(y+1)*f.w], f.dist[y*f.w:(y+1)*f.w]
			near.row(out, 0, float32(y))
			far.row(wide, 0, float32(y))
			for x, d := range dist {
				if inner {
					core := exp(-max(d, 0) * fade)
					out[x] = core*coreLight + (1-out[x])*2*nearLight + (1-wide[x])*2*farLight
					continue
				}
				core := exp(min(d, 0)*fade) * coreLight
				if f.alpha != nil {
					core *= f.alpha[f.near[y*f.w+x]]
				}
				out[x] = core + out[x]*nearGain + wide[x]*farGain
			}
		}
	})
}

// exp is e to the v for v up to zero, close enough for light.
func exp(v float32) float32 {
	if v < -16 {
		return 0
	}
	v = 1 + v/256
	v *= v
	v *= v
	v *= v
	v *= v
	v *= v
	v *= v
	v *= v
	return v * v
}

// strengthAt returns the strength of a glow at a time.
func (e Glow) strengthAt(now float64) float32 {
	k := e.Strength
	if e.Pulse > 0 {
		k *= 1 - e.Pulse*float32(0.5-0.5*math.Cos(2*math.Pi*math.Mod(now*float64(e.Speed), 1)))
	}
	if e.Flicker > 0 {
		k *= 1 - e.Flicker*flicker(now*float64(e.Speed))
	}
	return k
}

// flicker returns how much a bad lamp is off: it hums a little, and now and
// then it goes out for a moment.
func flicker(t float64) float32 {
	beat := func(rate float64, seed uint32) (float32, float32, float32) {
		i := math.Floor(t * rate)
		n := low64(i)
		return hashUnit(n, seed), hashUnit(n+1, seed), float32(t*rate - i)
	}
	a, b, at := beat(11, 1)
	off := 0.18 * lerp(a, b, at)
	if fit, _, _ := beat(1.3, 2); fit < 0.45 {
		if out, _, _ := beat(17, 3); out < 0.4 {
			off = 0.55 + 0.45*out/0.4
		}
	}
	return off
}

const lightSteps = 2048

// lights returns how bright a glow is and how white, by the light that
// [Renderer.shineAround] found, from 0 to fullLight times 2.
func lights(strength, heat float32) (table [lightSteps + 1][2]float32) {
	for i := range table {
		in := float32(i) / lightSteps * 2 * fullLight
		e := in * strength
		// Close to e while it is small, and never more than 1.
		bright := e / float32(math.Sqrt(math.Sqrt(float64(1+e*e*e*e))))
		over := e * e / (e*e + 14)
		hot := heat * smooth((in-0.35)/0.8)
		table[i] = [2]float32{bright, 1 - (1-over)*(1-hot)}
	}
	return table
}

func (p *plan) glow(r *Renderer, e Glow, filled bool) step { //nolint:gocognit // two loops over pixels, where calls cost too much
	f, s := p.field, p.shader(e.Paint, false)
	size := e.Size * p.scale
	kind := glowLayer
	if e.Inner {
		kind = innerGlowLayer
	}
	data := r.layer(layerKey{kind: kind, a: [2]float32{size}}, f.w*f.h,
		func(data []float32) { r.shineAround(data, size, p.letters.stroke, e.Inner) })
	table := lights(e.strengthAt(p.now), e.Heat)
	const index = lightSteps / (2 * fullLight)
	var ready []pixel // the light for a solid paint
	if s.solid {
		ready = make([]pixel, len(table))
		for i, l := range &table {
			ready[i] = glowing(&s.color, l)
		}
	}
	by := 1 / size
	return func(c *canvas, y int) {
		dist, light, letters := f.dist[y*f.w:(y+1)*f.w], data[y*f.w:(y+1)*f.w], f.cover[y*f.w:(y+1)*f.w]
		depth := func(x int) float32 { return abs(dist[x]) * by }
		if e.Inner {
			for _, sp := range f.spans[y] {
				s.ways(c.way[sp.from:sp.to], f, sp.from, y, 0, 0, depth)
				for x := sp.from; x < sp.to; x++ {
					i := min(int(light[x]*index+0.5), lightSteps)
					if ready != nil {
						c.face[x].light(&ready[i], 1)
					} else {
						l := glowing(s.at(c.way[x]), table[i])
						c.face[x].light(&l, 1)
					}
				}
			}
			return
		}
		s.ways(c.way, f, 0, y, 0, 0, depth)
		for x, v := range light {
			i := min(int(v*index+0.5), lightSteps)
			if i <= 0 {
				continue
			}
			cover := float32(1)
			if filled {
				if cover = 1 - letters[x]; cover <= 0 {
					continue
				}
			}
			if ready != nil {
				c.row[x].light(&ready[i], cover)
			} else {
				l := glowing(s.at(c.way[x]), table[i])
				c.row[x].light(&l, cover)
			}
		}
	}
}

// glowing returns the light of a color that is so bright and white.
func glowing(c *pixel, l [2]float32) pixel {
	most := max(c[0], c[1], c[2])
	if most <= 0 {
		return pixel{}
	}
	// A dark color gives little light, and none a dark one.
	bright := l[0] * most
	by := (1 - l[1]) / most
	return pixel{
		bright * (c[0]*by + l[1]),
		bright * (c[1]*by + l[1]),
		bright * (c[2]*by + l[1]),
		bright,
	}
}

// outlined reports whether one of the effects after a board is a line that ends
// where its front does.
func (p *plan) outlined(e Extrude, after []Effect) bool {
	for _, a := range after {
		if o, ok := a.(Outline); ok && e.Spread > 0 && o.Soft == 0 && abs(o.Offset+o.Width-e.Spread) < 0.01 && opaque(o.Paint, p.color) {
			return true
		}
	}
	return false
}

// extrude paints the sides. after are the effects that come later.
func (p *plan) extrude(r *Renderer, e Extrude, light float32, after []Effect, filled bool) step {
	f, s := p.field, p.shader(Paint{Colors: e.Paint.Colors, Stops: e.Paint.Stops, Speed: e.Paint.Speed, Kind: Contour}, false)
	n, spread := f.w*f.h, e.Spread*p.scale
	data := r.layer(layerKey{kind: sideLayer, a: [2]float32{e.Depth * p.scale, e.Angle}, b: [2]float32{light, spread}}, 3*n,
		func(data []float32) {
			f.addSlopes(r, true)
			f.sides(data[:n], data[n:2*n], data[2*n:], march{depth: e.Depth * p.scale, spread: spread}, e.Angle, light)
		})
	outlined := p.outlined(e, after)
	return func(c *canvas, y int) {
		cover, way, dark := data[y*f.w:(y+1)*f.w], data[n+y*f.w:n+(y+1)*f.w], data[2*n+y*f.w:2*n+(y+1)*f.w]
		letters, dist := f.cover[y*f.w:(y+1)*f.w], f.dist[y*f.w:(y+1)*f.w]
		// How much of each pixel is in the front, which faces the eye.
		front := c.cover
		for x, d := range dist {
			front[x] = f.band(d+spread, 0)
		}
		over := letters // what comes on top of the board
		if outlined {
			over = c.way
			copy(over, front)
		}
		f.alphaRow(y, front)
		for x, a := range cover {
			if a <= 0 || filled && letters[x] >= 1 {
				continue
			}
			side := a - front[x]
			if l := over[x]; l < 0.999 {
				// The side and what is on top often end at the same edge.
				side = a - max(front[x], l)
				a = max(a-l, 0)
				side /= max(a, 1e-6)
				a /= 1 - l
			} else {
				side /= a
			}
			color := *s.color4(way[x])
			k := 1 - e.Shade*dark[x]*max(side, 0)
			color[0] *= k
			color[1] *= k
			color[2] *= k
			if filled {
				c.row[x].beside(&color, a, letters[x])
			} else {
				c.row[x].over(&color, a)
			}
		}
	}
}

// sides looks from every pixel back to the letters, for the sides that it
// meets: how much of the pixel they cover, how deep they are, from 0 at the
// front to 1, and how much they face away from the light.
func (f *field) sides(cover, way, dark []float32, m march, angle, light float32) {
	m.f = f
	m.dx, m.dy = direction(angle)
	m.lx, m.ly = direction(light)
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		m := m
		for y := from; y < to; y++ {
			for x := range f.w {
				i := y*f.w + x
				cover[i] = 0
				if f.dist[i] < -m.depth-m.spread-1 {
					continue
				}
				m.x, m.y = float32(x), float32(y)
				m.walk()
				if m.cover > 0 {
					cover[i], way[i], dark[i] = m.cover, m.way/m.cover, m.dark/m.cover
				}
			}
		}
	})
}

// march walks from a pixel back to the front of the sides.
type march struct {
	f                *field
	depth, spread    float32
	dx, dy, lx, ly   float32
	x, y             float32
	cover, way, dark float32 // what it has met, the last two times cover
}

func (m *march) dist(t float32) float32 {
	return m.f.sample(m.f.dist, m.x-t*m.dx, m.y-t*m.dy) + m.spread
}

// walk looks for the letters on the way. A letter that it only touches covers
// a part of the pixel, and the walk goes on behind it.
func (m *march) walk() {
	const none, full = -0.5, 0.5 // where band is 0 and 1
	m.cover, m.way, m.dark = 0, 0, 0
	last := m.dist(0)
	best, level, where := last, last, float32(0)
	for t := float32(0); t < m.depth && best < full && m.cover < 0.99; {
		if -last > m.depth-t+1 {
			break
		}
		step := min(max(-last*0.95, 0.5), m.depth-t)
		t += step
		d := m.dist(t)
		if best > none && d <= none {
			m.touch(best, where)
			best, level = d, d
		}
		if d > best {
			best = d
		}
		if d > level+0.05 && level < 0 {
			level, where = d, t
			if d > 0 && last < 0 {
				where = t - step*d/(d-last)
			}
		}
		last = d
	}
	if best > none {
		m.touch(best, where)
	}
}

// touch adds a letter that the way meets at t, best pixels deep.
func (m *march) touch(best, t float32) {
	if best < 0 {
		// Steps may have missed the place where it is the nearest.
		for step := float32(0.25); step > 0.1; step /= 2 {
			for _, at := range [2]float32{t - step, t + step} {
				if at < 0 || at > m.depth {
					continue
				}
				if d := m.dist(at); d > best {
					best, t = d, at
				}
			}
		}
	}
	f := m.f
	px, py := m.x-t*m.dx, m.y-t*m.dy
	sx, sy := f.sample(f.slopeX, px, py), f.sample(f.slopeY, px, py)
	n := float32(math.Sqrt(float64(sx*sx+sy*sy))) + 1e-3
	a := f.band(best, 0)
	if f.alpha != nil {
		x, y := min(max(floor(px+0.5), 0), f.w-1), min(max(floor(py+0.5), 0), f.h-1)
		a *= f.alpha[f.near[y*f.w+x]]
	}
	a *= 1 - m.cover
	m.cover += a
	m.way += a * t / m.depth
	m.dark += a * (0.5 + 0.5*(sx*m.lx+sy*m.ly)/n)
}

func (p *plan) pattern(r *Renderer, e Pattern) step {
	f, s := p.field, p.faceShader(r, e.Paint)
	size, soft := e.Size*p.scale, e.Soft*p.scale
	if f.hard {
		size = max(whole(size), 2)
	}
	dx, dy := direction(e.Angle)
	// In repetitions, from the top left of the text.
	m := affine{dx / size, dy / size, 0, -dy / size, dx / size, 0}
	places := p.places(m)
	draw := figure(e, p.now*float64(e.Speed), size, soft)
	if f.hard && soft == 0 {
		smooth := draw
		draw = func(u, v float32) float32 { return f.band(smooth(u, v)-0.5, 0) }
	}
	row := func(out []float32, y int) {
		near := f.near[y*f.w : (y+1)*f.w]
		py := float32(f.rect.Min.Y+y) + 0.5
		for _, sp := range f.spans[y] {
			for x := sp.from; x < sp.to; x++ {
				at := &places[0]
				if len(places) > 1 {
					at = &places[near[x]]
				}
				out[x] = draw(at.at(float32(f.rect.Min.X+x)+0.5, py))
			}
		}
	}
	// Clouds take much longer than the rest, so those that stand still stay.
	var still []float32
	if e.Figure == Noise && e.Speed == 0 {
		key := layerKey{kind: cloudLayer, a: [2]float32{size, e.Amount}, b: [2]float32{e.Angle, e.Soft}}
		still = r.layer(key, f.w*f.h, func(data []float32) {
			parallel(f.h, rowGrain(f.w), func(from, to int) {
				for y := from; y < to; y++ {
					row(data[y*f.w:(y+1)*f.w], y)
				}
			})
		})
	}
	return func(c *canvas, y int) {
		cover := c.cover
		if still != nil {
			cover = still[y*f.w : (y+1)*f.w]
		} else {
			row(cover, y)
		}
		for _, sp := range f.spans[y] {
			way := c.way[sp.from:sp.to]
			s.ways(way, f, sp.from, y, 0, 0, s.inwards(y))
			for i := range way {
				if a := cover[sp.from+i]; a > 0 {
					c.face[sp.from+i].over(s.color4(way[i]), a)
				}
			}
		}
	}
}

// places returns m for each letter, as it moves with it, or once if none move.
func (p *plan) places(m affine) []affine {
	if p.poses == nil {
		return []affine{m}
	}
	all := make([]affine, len(p.poses))
	for i := range all {
		all[i] = m
		if back, ok := p.poses[i].back(&p.letters.glyphs[i]); ok {
			all[i] = m.before(back)
		}
	}
	return all
}

// figure returns how much of a pattern is at a place, in repetitions. size is
// one of them in pixels, and turns how many the pattern has moved.
func figure(e Pattern, turns float64, size, soft float32) func(u, v float32) float32 {
	amount := e.Amount
	shift := float32(math.Mod(turns, 2)) // checks repeat after two
	switch e.Figure {
	case Dots:
		return dots(amount, shift, size, soft)
	case Checks:
		// Two squares in every two by two fields, that stand corner to corner
		// at a half. Above that, two holes get smaller.
		holes := amount > 0.5
		if holes {
			amount = 1 - amount
		}
		square := stripes(float32(math.Sqrt(float64(amount)/2)), 2*size, soft)
		return func(u, v float32) float32 {
			u, v = (u-shift)/2-0.25, v/2-0.25
			if holes {
				return 1 - square(u)*square(v+0.5) - square(u+0.5)*square(v)
			}
			return square(u)*square(v) + square(u+0.5)*square(v+0.5)
		}
	case Noise:
		steep := size / 1.8 // pixels for the whole range of the clouds
		// Only near the ends it must make room for the edges.
		k := 2*amount - 1
		room := k * k * k * k * k * (soft + 0.5)
		by := newDrift(turns)
		return func(u, v float32) float32 {
			n := clouds(u, v, &by, 7)
			return band((n-(1-amount))*steep+room, soft)
		}
	}
	line := stripes(amount, size, soft)
	return func(u, _ float32) float32 { return line(u - shift - 0.5) }
}

// tooth is the distance to the nearest whole number.
func tooth(v float32) float32 { return abs(v - float32(floor(v+0.5))) }

// stripes returns how much of a pixel is in stripes around the whole numbers,
// each as wide as the share of the repetition that it paints.
func stripes(share, size, soft float32) func(v float32) float32 {
	half := share * size / 2
	soft = min(soft, size/2)
	line := func(d float32) float32 { return band(half+d, soft) - band(d-half, soft) }
	far := half+soft+0.5 > size // more than the two next to it matter
	return func(v float32) float32 {
		d := tooth(v) * size
		a := line(d) + line(size-d)
		if far {
			a += line(size+d) + line(2*size-d)
		}
		return min(a, 1)
	}
}

// dots returns how much of a pixel is in round dots. Each row of them stands
// between the dots of the next one, as in print.
func dots(amount, shift, size, soft float32) func(u, v float32) float32 {
	apart := size / math.Sqrt2 // from a dot to the next, in a grid that is turned by 45 degrees
	soft = min(soft, size/2)
	r, ink := dotRadius(amount, apart, soft)
	alone := r+soft+0.5 <= apart/2
	return func(u, v float32) float32 {
		u -= shift
		a, b := tooth(u+v)*apart, tooth(u-v)*apart
		if alone {
			return band(r-float32(math.Sqrt(float64(a*a+b*b))), soft) * ink
		}
		return dotsAround(a, b, r, apart, soft)
	}
}

// dotsAround adds up a dot that is a, b away and the three behind.
func dotsAround(a, b, r, apart, soft float32) float32 {
	var sum float32
	for _, x := range [2]float32{a, apart - a} {
		for _, y := range [2]float32{b, apart - b} {
			sum += band(r-float32(math.Sqrt(float64(x*x+y*y))), soft)
		}
	}
	return min(sum, 1)
}

// dotRadius returns how large dots are that cover a share of the area, with
// the edges that they have, and how strong.
func dotRadius(share, apart, soft float32) (r, ink float32) {
	reach := soft + 0.5
	edge := reach * reach / 5 // what an edge of this width adds, over pi
	if soft == 0 {
		edge = 1.0 / 12
	}
	square := share * apart * apart / math.Pi
	r, ink = reach, 1
	if least := reach*reach + edge; square < least {
		ink = square / least
	} else {
		r = float32(math.Sqrt(float64(square - edge)))
	}
	if r+reach <= apart/2 {
		return r, ink
	}
	// They touch. Look for the radius, by the part of the grid that all others
	// mirror.
	const steps = 24
	area := func(r float32) float32 {
		var sum, all float32
		for i := range steps {
			for j := range i + 1 {
				weight := float32(2)
				if i == j {
					weight = 1
				}
				a, b := (float32(i)+0.5)*apart/(2*steps), (float32(j)+0.5)*apart/(2*steps)
				sum += weight * dotsAround(a, b, r, apart, soft)
				all += weight
			}
		}
		return sum / all
	}
	lo, hi := -reach, apart/math.Sqrt2+reach
	for range 16 {
		if middle := (lo + hi) / 2; area(middle) < share {
			lo = middle
		} else {
			hi = middle
		}
	}
	if share >= 1 {
		hi = apart/math.Sqrt2 + reach
	}
	return hi, 1
}

// passTime is how long a shine takes to cross the text, in seconds.
const passTime = 1.0

func (p *plan) shine(r *Renderer, e Shine) step {
	f, s := p.field, p.faceShader(r, e.Paint)
	ink := p.letters.ink
	dx, dy := direction(e.Angle)
	lo, hi := across(ink, dx, dy)
	width := or(e.Width*p.scale, float32(ink.Dy()))
	middle := lerp(lo, hi, e.At)
	if e.Every > 0 {
		every := e.Every.Seconds()
		at := math.Mod(p.now, every) / math.Min(every, passTime)
		if at >= 1 {
			return func(*canvas, int) {}
		}
		middle = lerp(lo-width/2, hi+width/2, float32(at))
	}
	return func(c *canvas, y int) {
		across := (float32(f.rect.Min.Y+y)+0.5)*dy - middle
		for _, sp := range f.spans[y] {
			way := c.way[sp.from:sp.to]
			s.ways(way, f, sp.from, y, 0, 0, s.inwards(y))
			for i := range way {
				d := ((float32(f.rect.Min.X+sp.from+i)+0.5)*dx + across) * 2 / width
				if d = 1 - d*d; d > 0 {
					c.face[sp.from+i].light(s.color4(way[i]), d*d)
				}
			}
		}
	}
}

func (p *plan) dissolve(r *Renderer, e Dissolve) step {
	if e.Amount >= 1 {
		return func(c *canvas, _ int) { clear(c.row) }
	}
	f, s := p.field, p.shader(e.Paint, false)
	size := e.Size * p.scale
	data := r.layer(layerKey{kind: holesLayer, a: [2]float32{size, math.Float32frombits(e.Seed & 0xffff)}, b: [2]float32{math.Float32frombits(e.Seed >> 16)}}, f.w*f.h,
		func(data []float32) {
			parallel(f.h, rowGrain(f.w), func(from, to int) {
				for y := from; y < to; y++ {
					v := (float32(f.rect.Min.Y+y) + 0.5) / size
					for x := range f.w {
						data[y*f.w+x] = clouds((float32(f.rect.Min.X+x)+0.5)/size, v, &drift{}, e.Seed*3+101)
					}
				}
			})
		})
	width := e.Edge * p.scale * smooth(e.Amount*4) // the fire starts small
	return func(c *canvas, y int) {
		row := data[y*f.w : (y+1)*f.w]
		above, below := data[max(y-1, 0)*f.w:], data[min(y+1, f.h-1)*f.w:]
		s.ways(c.way, f, 0, y, 0, 0, func(int) float32 { return 0 })
		for x := range c.row {
			px := &c.row[x]
			if px[3] <= 0 {
				continue
			}
			// The distance to the edge of a hole.
			gx := (row[min(x+1, f.w-1)] - row[max(x-1, 0)]) / 2
			gy := (below[x] - above[x]) / 2
			steep := float32(math.Sqrt(float64(gx*gx+gy*gy))) + 0.15/size
			d := (row[x] - e.Amount) / steep
			if d <= -1 {
				*px = pixel{}
				continue
			}
			if width > 0 && d < width {
				way := c.way[x]
				if s.kind == Contour {
					way = max(d, 0) / width
				}
				burn := *s.color4(way)
				burn.scale(px[3] / max(burn[3], 1e-3))
				// Soft shadows and light around the letters hardly burn.
				k := smooth(2*(1-max(d, 0)/width)) * px[3] * px[3] * s.color4(way)[3]
				for i := range px {
					px[i] = lerp(px[i], burn[i], k)
				}
			}
			px.scale(f.band(d, 0))
		}
	}
}

func (p *plan) glitch(e Glitch) step {
	f := p.field
	size := e.Size * p.scale
	moment := low64(math.Floor(p.now * float64(e.Speed)))
	seed := hash(e.Seed, moment, 77)
	force := float32(1)
	if e.Speed > 0 {
		// Sometimes almost nothing happens.
		force = 0.15 + 0.85*smooth(hashUnit(seed, 1)*1.6-0.3)
	}
	// Strips from the top of the field, by the height of the text.
	ink := p.letters.ink
	shifts := make([]float32, f.h)
	end := float32(ink.Min.Y - f.rect.Min.Y)
	for y, i := floor(end), uint32(10); y < f.h; i += 3 {
		end += max(hashUnit(seed, i)*hashUnit(seed, i)*0.35*float32(ink.Dy()), 0.02*float32(ink.Dy()), 1)
		var by float32
		if hashUnit(seed, i+1) < 0.45 {
			by = hashSigned(seed, i+2) * 0.7 * size * force
			if f.hard {
				by = whole(by)
			}
		}
		for ; float32(y) < end-0.5; y++ {
			if y >= 0 && y < f.h {
				shifts[y] = by
			}
		}
	}
	split := (0.12 + 0.18*hashUnit(seed, 2)) * size * force
	if hashUnit(seed, 3) < 0.5 {
		split = -split
	}
	if f.hard {
		split = whole(split)
	}
	return func(c *canvas, y int) {
		copy(c.copy, c.row)
		from := c.copy
		at := func(x, channel int, by float32) (color, alpha float32) {
			u := float32(x) - by
			i := floor(u)
			k := u - float32(i)
			if i >= 0 && i < len(from) {
				color, alpha = from[i][channel]*(1-k), from[i][3]*(1-k)
			}
			if i+1 >= 0 && i+1 < len(from) {
				color += from[i+1][channel] * k
				alpha += from[i+1][3] * k
			}
			return color, alpha
		}
		by := shifts[y]
		for x := range c.row {
			r, ra := at(x, 0, by+split)
			g, ga := at(x, 1, by)
			b, ba := at(x, 2, by-split)
			c.row[x] = pixel{r, g, b, max(ra, ga, ba)}
		}
	}
}

func (p *plan) reflection(e Reflection, below int) step {
	f := p.field
	ink := p.letters.ink.Sub(f.rect.Min)
	floor := min(ink.Max.Y, f.h)
	gap := int(e.Gap*p.scale + 0.5)
	high := e.Height * float32(ink.Dy())
	return func(c *canvas, y int) {
		deep := y - floor - gap
		k := 1 - (float32(deep)+0.5)/high
		from := floor - 1 - deep
		if deep < 0 || k <= 0 || from < 0 {
			return
		}
		if c.below == nil {
			c.below = newCanvas(f.w)
		}
		p.run(c.below, from, below)
		k *= e.Opacity
		for x := range c.row {
			px := &c.row[x]
			if free := 1 - px[3]; free > 0 {
				for i, v := range c.below.row[x] {
					px[i] += v * k * free
				}
			}
		}
	}
}

func (p *plan) custom(e Func) step {
	f := p.field
	reach := e.Reach * p.scale
	wide, high := max(p.size.Width, 1e-3), max(p.size.Height, 1e-3)
	return func(c *canvas, y int) {
		v := (float32(f.rect.Min.Y+y) + 0.5) / p.scale
		for x := range c.row {
			i := y*f.w + x
			cover := f.band(f.dist[i]+reach+0.5, 0)
			if cover <= 0 {
				continue
			}
			px := &c.row[x]
			u := (float32(f.rect.Min.X+x) + 0.5) / p.scale
			sx, sy := f.slopeX[i], f.slopeY[i]
			n := float32(math.Sqrt(float64(sx*sx+sy*sy))) + 1e-6
			at := Pixel{
				X: u, Y: v, U: u / wide, V: v / high,
				Distance: f.dist[i] / p.scale, EdgeX: sx / n, EdgeY: sy / n,
				Letter: int(f.near[i]), Time: p.now,
			}
			if px[3] > 0 {
				at.Below = widget.Color{R: px[0] / px[3], G: px[1] / px[3], B: px[2] / px[3], A: px[3]}
			}
			color := premultiply(cleanColor(e.Color(at)))
			px.over(&color, cover)
		}
	}
}
