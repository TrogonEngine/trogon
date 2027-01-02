package textfx

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// How far letters come from when they appear, in heights of a line.
const (
	riseHeight    = 0.6
	focusBlur     = 0.16 // standard deviation
	zoomOver      = 0.1  // how much larger than its size a letter gets
	springHeight  = 0.7
	scatterHeight = 1.6
	swirlHeight   = 1.1
)

// pose is where a letter is at a time.
type pose struct {
	// turn is a matrix around the pivot of the letter, and move what follows.
	turn   [4]float32
	move   [2]float32
	alpha  float32
	blur   float32 // standard deviation in pixels
	bright float32 // how much of it is white light, from 0 to 1
}

var still = pose{turn: [4]float32{1, 0, 0, 1}, alpha: 1}

// stage is what letters must know to move together.
type stage struct {
	letters    *letters
	now        float64
	scale      float32
	lineHeight float32 // in pixels
}

// poses returns where the letters are, or nil if they all are at their place.
func (l *letters) poses(effects []Effect, now float64, lineHeight, scale float32) []pose {
	var out []pose
	s := stage{l, now, scale, lineHeight * scale}
	for _, e := range effects {
		switch e.(type) {
		case Move, Reveal:
		default:
			continue
		}
		if out == nil {
			out = make([]pose, len(l.glyphs))
			for i := range out {
				out[i] = still
			}
		}
		switch e := e.(type) {
		case Move:
			s.move(out, e)
		case Reveal:
			for i := range out {
				out[i].reveal(e, i, len(out), s.lineHeight)
			}
		}
	}
	for i := range out {
		if out[i] != still {
			return out
		}
	}
	return nil
}

// wholePixels moves letters by no part of a pixel, so that their stems keep
// their width.
func wholePixels(poses []pose) {
	for i := range poses {
		for j, v := range poses[i].move {
			poses[i].move[j] = float32(math.Round(float64(v)))
		}
	}
}

// matrix puts a matrix after what the letter does around its pivot.
func (p *pose) matrix(a, b, c, d float32) {
	m := p.turn
	p.turn = [4]float32{a*m[0] + b*m[2], a*m[1] + b*m[3], c*m[0] + d*m[2], c*m[1] + d*m[3]}
}

func (p *pose) rotate(radians float64) {
	s, c := math.Sincos(radians)
	p.matrix(float32(c), -float32(s), float32(s), float32(c))
}

func (p *pose) zoom(by float32) { p.matrix(by, 0, 0, by) }

// around applies a matrix around a point instead of the pivot, and then moves
// that point.
func (p *pose) around(g *glyph, m [4]float32, from, to [2]float32) {
	x, y := g.pivot[0]+p.move[0]-from[0], g.pivot[1]+p.move[1]-from[1]
	p.matrix(m[0], m[1], m[2], m[3])
	p.move = [2]float32{to[0] + m[0]*x + m[1]*y - g.pivot[0], to[1] + m[2]*x + m[3]*y - g.pivot[1]}
}

func middleOf(r image.Rectangle) [2]float32 {
	return [2]float32{float32(r.Min.X+r.Max.X) / 2, float32(r.Min.Y+r.Max.Y) / 2}
}

// beat is how far a letter is in its motion.
type beat struct {
	turns float64 // how many times it has moved, which begins anew with each play
	at    float32 // in this one, from 0 to 1
	force float32 // from 0 at rest to 1, for motions that do not begin at rest
}

// beat returns where letter i of n is in its motion.
func (e Move) beat(i, n int, now float64) beat {
	if e.Every <= 0 {
		turns := now*float64(e.Speed) - float64(i)*float64(e.Delay)
		return beat{turns, float32(turns - math.Floor(turns)), 1}
	}
	every, rate := e.Every.Seconds(), math.Abs(float64(e.Speed))
	delay := float64(e.Delay)
	wait := float64(i) * delay
	if delay < 0 {
		wait = float64(i-n+1) * delay
	}
	whole := 1 + float64(max(n-1, 0))*math.Abs(delay)
	rate = max(rate, whole/every)
	at := min(max(math.Mod(now, every)*rate-wait, 0), 1)
	b := beat{at, float32(at), smooth(float32(min(at, 1-at)) * 5)}
	if e.Speed < 0 {
		b.turns, b.at = 1-b.turns, 1-b.at
	}
	return b
}

// key is a value at a time from 0 to 1.
type key struct{ at, v float32 }

// curve runs through keys and rests a moment at each of them.
type curve []key

func (c curve) value(at float32) float32 {
	for i := 1; i < len(c); i++ {
		if a, b := c[i-1], c[i]; at < b.at {
			return lerp(a.v, b.v, smooth((at-a.at)/(b.at-a.at)))
		}
	}
	return c[len(c)-1].v
}

var (
	// A nod goes down, up a little, down again, and swings out.
	nodding = curve{{0, 0}, {0.08, -0.18}, {0.24, 1}, {0.38, -0.3}, {0.52, 0.8}, {0.66, -0.16}, {0.78, 0.12}, {0.88, 0}, {1, 0}}
	// Text that swells takes a breath, gets too large, stays, and goes back.
	growing   = curve{{0, 0}, {0.08, -0.12}, {0.26, 1}, {0.34, 0.9}, {0.42, 0.95}, {0.7, 0.95}, {0.84, -0.06}, {0.92, 0.02}, {1, 0}}
	trembling = curve{{0.2, 0}, {0.34, 1}, {0.62, 1}, {0.74, 0}}
	shrinking = curve{{0, 0}, {0.07, -0.06}, {0.3, 1}, {0.38, 0.94}, {0.46, 1}, {0.64, 1}, {0.82, -0.12}, {0.91, 0.03}, {1, 0}}
	// Letters that fly apart draw together first, burst, hang, and snap back.
	bursting = curve{{0, 0}, {0.1, -0.06}, {0.11, -0.05}, {0.34, 0.88}, {0.56, 1}, {0.8, -0.03}, {0.9, 0.01}, {1, 0}}
	// A letter that opens goes out, and comes from a point, brighter than it is.
	opening  = curve{{0, 0}, {0.16, 1}, {0.2, 1}, {0.5, -0.14}, {0.66, 0.03}, {0.78, 0}, {1, 0}}
	lighting = curve{{0, 0}, {0.18, 1}, {0.3, 1}, {0.75, 0}, {1, 0}}
	turning  = curve{{0, 0}, {0.1, -0.03}, {0.62, 1.04}, {0.74, 0.99}, {0.84, 1}, {1, 1}}
)

// move moves all letters.
func (s *stage) move(poses []pose, e Move) {
	glyphs := s.letters.glyphs
	switch e.Motion {
	case Nod, Grow, Shrink:
		s.together(poses, e)
		return
	case Ripple:
		s.ripple(poses, e)
		return
	}
	for i := range poses {
		poses[i].add(e, &glyphs[i], uint32(i), e.beat(i, len(poses), s.now), s)
	}
}

// together moves the text as one thing.
func (s *stage) together(poses []pose, e Move) {
	b := e.beat(0, 1, s.now)
	ink := s.letters.ink
	c := middleOf(ink)
	var tremble, tip float32
	k := float32(1)
	switch e.Motion {
	case Nod:
		tip = nodding.value(b.at) * min(max(e.Size, -80), 80)
	case Grow:
		k = 1 + growing.value(b.at)*e.Size/100
		tremble = trembling.value(b.at) * e.Size / 100
	case Shrink:
		k = 1 - shrinking.value(b.at)*min(e.Size, 100)/100
	}
	if tip == 0 {
		for i := range poses {
			g := &s.letters.glyphs[i]
			poses[i].around(g, [4]float32{max(k, 0), 0, 0, max(k, 0)}, c, c)
			if tremble != 0 {
				poses[i].shiver(uint32(i), s.now*11, tremble*0.06*s.lineHeight, tremble*0.09)
			}
		}
		return
	}
	// The eye sees the letters on a plane that turns around a line through
	// their feet. Each of them is small enough to stay flat.
	sin, cos := math.Sincos(float64(tip) * math.Pi / 180)
	sx, cx := float32(sin), float32(cos)
	far := max(1.2*float32(ink.Dx()), 5*float32(ink.Dy()))
	foot := float32(ink.Max.Y)
	for i := range poses {
		g := &s.letters.glyphs[i]
		at := middleOf(g.ink)
		x, y := at[0]-c[0], at[1]-foot
		near := far / max(far+y*sx, far/4)
		grow := -near * near / far * sx
		poses[i].around(g, [4]float32{near, x * grow, 0, cx * (near + y*grow)}, at, [2]float32{c[0] + x*near, foot + y*cx*near})
	}
}

// ripple makes letters larger one after the other, and the others make room.
func (s *stage) ripple(poses []pose, e Move) {
	wide := make(map[int]float32) // how much each line grows
	grows := make([]float32, len(poses))
	for i := range poses {
		b := e.beat(i, len(poses), s.now)
		// One hump in the first two thirds.
		hump := smooth(1 - abs(b.at/0.66*2-1))
		g := &s.letters.glyphs[i]
		grows[i] = max(hump*e.Size/100, -1)
		wide[g.line] += grows[i] * float32(g.ink.Dx())
	}
	done := make(map[int]float32)
	for i := range poses {
		g := &s.letters.glyphs[i]
		by := grows[i] * float32(g.ink.Dx())
		at := middleOf(g.ink)
		to := [2]float32{at[0] + done[g.line] + by/2 - wide[g.line]/2, at[1] - grows[i]*0.12*s.lineHeight}
		done[g.line] += by
		poses[i].around(g, [4]float32{1 + grows[i], 0, 0, 1 + grows[i]}, at, to)
	}
}

// shiver moves a letter at random by a few pixels and radians, several times
// in a unit of t.
func (p *pose) shiver(letter uint32, t float64, far, turn float32) {
	step := math.Floor(t)
	seed := hash(letter, low64(step), 31)
	next := hash(letter, low64(step)+1, 31)
	f := smooth(float32(t - step))
	p.move[0] += lerp(hashSigned(seed, 1), hashSigned(next, 1), f) * far
	p.move[1] += lerp(hashSigned(seed, 2), hashSigned(next, 2), f) * far
	p.rotate(float64(lerp(hashSigned(seed, 3), hashSigned(next, 3), f) * turn))
}

// add moves one letter.
func (p *pose) add(e Move, g *glyph, i uint32, b beat, s *stage) {
	size := e.Size * s.scale
	wave := float32(math.Sin(2*math.Pi*float64(b.at))) * b.force
	switch e.Motion {
	case Wave:
		p.move[1] -= wave * size
	case Shake:
		step := math.Floor(b.turns)
		seed := i*0x9e3779b1 + low64(step)
		f := smooth(float32(b.turns - step))
		p.move[0] += lerp(hashSigned(seed, 1), hashSigned(seed+1, 1), f) * size * b.force
		p.move[1] += lerp(hashSigned(seed, 2), hashSigned(seed+1, 2), f) * size * b.force
	case Swing:
		p.rotate(float64(wave*min(max(e.Size, -180), 180)) * math.Pi / 180)
	case Bounce:
		p.bounce(e, b.at, size)
	case Breathe:
		p.zoom(max(1+wave*e.Size/100, 0))
	case Jitter:
		p.shiver(i, b.turns*14, size*b.force, b.force*min(abs(size)/max(s.lineHeight, 1), 1))
	case Explode:
		p.explode(g, i, bursting.value(b.at), size, middleOf(s.letters.ink))
	case Bloom:
		k := opening.value(b.at)
		c := middleOf(g.ink)
		small := max(1-k*e.Size/100, 0)
		p.around(g, [4]float32{small, 0, 0, small}, c, c)
		light := lighting.value(b.at)
		p.bright = max(p.bright, light)
		p.alpha *= 1 - smooth(k*1.6-0.6)
		p.blur = max(p.blur, max(k, 0)*0.06*s.lineHeight)
	case Jelly:
		// It swings out three times, and keeps its area.
		a := e.Size / 100 * exp(-4*b.at) * (1 - b.at) * float32(math.Sin(6*math.Pi*float64(b.at)))
		high := max(1-1.6*a, 0.1)
		p.matrix(1/high, 0, 0, high)
	case Float:
		p.float(i, b, size, s.lineHeight)
	case Flip:
		a := float64(turning.value(b.at)) * float64(e.Size) * math.Pi / 180
		sin, cos := math.Sincos(a)
		c := middleOf(g.ink)
		// A card that stands up is nearer to the eye.
		up := 1 + 0.08*float32(abs(float32(sin)))
		p.around(g, [4]float32{float32(cos) * up, 0, 0, up}, c, c)
	}
}

// bounce lets a letter hop. With a rest after it, it bounces out, and lands
// softly on its feet.
func (p *pose) bounce(e Move, at, size float32) {
	if e.Every <= 0 {
		p.move[1] -= 4 * at * (1 - at) * size
		return
	}
	const first, second, third = 0.55, 0.85, 1.0
	hop := func(from, to, high float32) float32 {
		u := (at - from) / (to - from)
		return 4 * u * (1 - u) * high
	}
	var high float32
	switch {
	case at < first:
		high = hop(0, first, 1)
	case at < second:
		high = hop(first, second, 0.3)
	default:
		high = hop(second, third, 0.08)
	}
	p.move[1] -= high * size
	press := func(when, by float32) float32 { return by * max(1-abs(at-when)/0.07, 0) }
	if flat := press(first, 0.16) + press(second, 0.06); flat > 0 && size > 0 {
		p.matrix(1+flat*0.6, 0, 0, 1-flat)
	}
}

// explode moves a letter away from the middle of the text, each on its own way.
func (p *pose) explode(g *glyph, i uint32, k, size float32, middle [2]float32) {
	c := middleOf(g.ink)
	x, y := float64(c[0]-middle[0]), float64(c[1]-middle[1])
	a := math.Atan2(y+float64(hashSigned(i, 41))*float64(g.ink.Dy()), x) + 0.5*float64(hashSigned(i, 42))
	far := size * k * (0.55 + 0.45*hashUnit(i, 43))
	sin, cos := math.Sincos(a)
	turn := float64(k * hashSigned(i, 44) * 1.2)
	grow := 1 + 0.25*k*hashSigned(i, 45)
	s, t := math.Sincos(turn)
	m := [4]float32{float32(t) * grow, -float32(s) * grow, float32(s) * grow, float32(t) * grow}
	p.around(g, m, c, [2]float32{c[0] + float32(cos)*far, c[1] + float32(sin)*far})
}

// float lets a letter drift on a way that comes back to its start.
func (p *pose) float(i uint32, b beat, size, lineHeight float32) {
	swing := func(n uint32, times float64) float32 {
		return float32(math.Sin(2 * math.Pi * (float64(b.at)*times + float64(hashUnit(i, 50+n)))))
	}
	p.move[0] += (0.6*swing(0, 1) + 0.25*swing(1, 2)) * size * b.force
	p.move[1] += (0.7*swing(2, 1) + 0.3*swing(3, 2)) * size * b.force
	p.rotate(float64(swing(4, 1) * b.force * min(abs(size)/max(lineHeight, 1), 1) * 0.6))
}

func (p *pose) reveal(e Reveal, i, n int, lineHeight float32) {
	over := float64(e.Overlap)
	amount := float64(e.Amount)
	at := float32(min(max((amount*(float64(n)+over)-float64(i))/(1+over), 0), 1))
	left := 1 - at
	if left == 0 {
		return
	}
	switch e.Entrance {
	case Rise:
		p.move[1] += left * left * left * riseHeight * lineHeight
		p.alpha *= min(at*2, 1)
	case Drop:
		p.move[1] -= (1 - bounceIn(at)) * riseHeight * lineHeight
		p.alpha *= min(at*4, 1)
	case Zoom:
		// Past the full size by a tenth, and back.
		const back = 1.70158
		p.zoom(max(1-left*left*((back+1)*left-back), 0))
		p.alpha *= min(at*4, 1)
	case Type:
		if amount*float64(n) < float64(i+1)-1e-4 {
			p.alpha = 0
		}
	case Focus:
		p.blur = max(p.blur, left*left*focusBlur*lineHeight)
		p.alpha *= at * at * (3 - 2*at)
	case Spring:
		away := swingOut(at)
		p.move[1] += away * springHeight * lineHeight
		// Stretched while it is fast.
		fast := max(away, 0) * 0.35
		p.matrix(1-0.5*fast, 0, 0, 1+fast)
		p.alpha *= min(at*4, 1)
	case Turn:
		sin, cos := math.Sincos(float64(swingOut(at)) * math.Pi / 2)
		p.matrix(float32(cos), 0, float32(sin)*0.18, 1)
		p.alpha *= min(at*5, 1)
	case Scatter:
		k := left * left * left
		sin, cos := math.Sincos(2 * math.Pi * float64(hashUnit(low(i), 61)))
		far := k * scatterHeight * lineHeight * (0.5 + 0.5*hashUnit(low(i), 62))
		p.move[0] += float32(cos) * far
		p.move[1] += float32(sin) * far
		p.rotate(float64(k * hashSigned(low(i), 63) * 2.5))
		p.alpha *= smooth(at * 2)
	case Swirl:
		k := left * left
		sin, cos := math.Sincos(float64(k) * 1.5 * math.Pi)
		p.move[0] += float32(sin) * k * swirlHeight * lineHeight
		p.move[1] -= (1 - float32(cos)*at) * k * 0.7 * swirlHeight * lineHeight
		p.zoom(1 - 0.8*k)
		p.rotate(-float64(k) * 2 * math.Pi)
		p.alpha *= smooth(at * 2.5)
	default:
		p.alpha *= at
	}
}

// swingOut runs from 1 to 0 as a spring that lets go.
func swingOut(at float32) float32 {
	return exp(-5*at) * (1 - at) * float32(math.Cos(3*math.Pi*float64(at)))
}

// bounceIn runs from 0 to 1 as a ball that falls and bounces.
func bounceIn(t float32) float32 {
	const n, d = 7.5625, 2.75
	switch {
	case t < 1/d:
		return n * t * t
	case t < 2/d:
		t -= 1.5 / d
		return n*t*t + 0.75
	case t < 2.5/d:
		t -= 2.25 / d
		return n*t*t + 0.9375
	default:
		t -= 2.625 / d
		return min(n*t*t+0.984375, 1)
	}
}

// far is how far letters leave their place: to both sides, up and down.
type far struct{ left, up, down float32 }

func (f *far) add(left, up, down float32) {
	f.left, f.up, f.down = f.left+left, f.up+up, f.down+down
}

// turned adds what letters need to turn by some degrees around a point of them.
func (f *far) turned(degrees float32, size geometry.Size) {
	// No letter is wider than the text, which may be one word.
	turn := float64(min(abs(degrees), 180)) * math.Pi / 180
	sin := float32(math.Sin(min(turn, math.Pi/2)))
	back := float32(1 - math.Cos(turn))
	f.add(sin*size.Height+back*size.Width/2, sin*size.Width/2+back*size.Height, sin*size.Width/2+back*size.Height)
}

// moveReach returns how far letters leave their place.
func moveReach(effects []Effect, size geometry.Size) geometry.Insets {
	var f far
	for _, e := range effects {
		switch e := e.(type) {
		case Move:
			f.move(e, size)
		case Reveal:
			f.reveal(e.Entrance, size)
		}
	}
	if f.left+f.up+f.down > 0 {
		// Letters between two pixels have softer edges.
		f.add(1, 1, 1)
	}
	return geometry.Insets{Left: f.left, Right: f.left, Top: f.up, Bottom: f.down}
}

func (f *far) move(e Move, size geometry.Size) {
	by := abs(e.Size)
	w, h := size.Width, size.Height
	k := by / 100
	switch e.Motion {
	case Wave:
		f.add(0, by, by)
	case Shake:
		f.add(by, by, by)
	case Swing:
		f.turned(by, size)
	case Bounce:
		f.add(0, max(e.Size, 0), max(-e.Size, 0))
		if e.Every > 0 {
			f.add(0.05*w, 0, 0.03*h)
		}
	case Breathe:
		f.add(k*w/2, k*h, k*h)
	case Nod:
		// The eye is no nearer than to make the text a third larger.
		sin := float32(math.Sin(min(float64(by), 80) * math.Pi / 180))
		f.add(sin*0.15*w, sin*0.35*h, sin*0.2*h)
	case Jitter:
		// A small turn, as [pose.add] makes it.
		f.add(by*1.5, by*1.5, by*1.5)
	case Ripple:
		f.add(k*w/2, k*(h/2+0.12*h), k*h/2)
	case Grow:
		f.add(k*(w/2+0.2*h), k*(h/2+0.2*h), k*(h/2+0.2*h))
	case Shrink:
		f.add(0.15*k*w, 0.15*k*h, 0.15*k*h)
	case Explode:
		f.add(by+0.7*h, by+0.5*h, by+0.5*h)
	case Bloom:
		f.add(0.14*k*h+0.18*h, 0.1*k*h+0.18*h, 0.1*k*h+0.18*h)
	case Jelly:
		high := 1.6 * 0.55 * k // of the first swing
		f.add(min(high/max(1-high, 0.1), 9)*h/2, high*h, high*h/3)
	case Float:
		f.add(by*1.2, by*1.3, by*1.3)
	case Flip:
		f.add(0.1*h, 0.08*h, 0.08*h)
	}
}

func (f *far) reveal(e Entrance, size geometry.Size) {
	h := size.Height
	switch e {
	case Rise:
		f.add(0, 0, riseHeight*h)
	case Drop:
		f.add(0, riseHeight*h, 0)
	case Zoom:
		f.add(zoomOver*size.Width/2, zoomOver*h, zoomOver*h)
	case Focus:
		by := focusBlur * blurReach * h
		f.add(by, by, by)
	case Spring:
		f.add(0, 0.3*h, (springHeight+0.1)*h)
	case Turn:
		f.add(0, 0.2*h, 0.2*h)
	case Scatter:
		f.add((scatterHeight+0.5)*h, (scatterHeight+0.5)*h, (scatterHeight+0.5)*h)
	case Swirl:
		f.add((swirlHeight+0.3)*h, 1.6*swirlHeight*h, 0.8*h)
	}
}
