package textfx

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// mostGrains is how many grains an effect may have at once.
const mostGrains = 4000

// habit is how the grains of a kind live.
type habit struct {
	many       float32 // for air as large as a line is high, times the size of one
	life, more float32 // seconds at least, and up to so many more
	light      bool
	colors     []widget.Color // for a paint without any
}

func hexes(all ...uint32) []widget.Color {
	out := make([]widget.Color, len(all))
	for i, h := range all {
		out[i] = widget.Hex(h)
	}
	return out
}

var habits = [...]habit{
	Sparkles: {0.5, 0.7, 1.1, true, hexes(0xfff4d0, 0xffffff)},
	Sparks:   {1.3, 0.6, 0.9, true, hexes(0xffc040, 0xff7a1a, 0xff4a10)},
	Snow:     {1.4, 4, 4, false, hexes(0xffffff, 0xe8f4ff)},
	Confetti: {0.9, 2.2, 1.6, false, hexes(0xff4d6a, 0xffc83d, 0x3ddc84, 0x3db8ff, 0xa264ff, 0xff8ad1)},
	Bubbles:  {0.45, 2, 2.4, true, hexes(0xc8f0ff, 0xffffff)},
	Dust:     {1.6, 3, 4, true, hexes(0xfff2d8, 0xffffff)},
	Petals:   {0.5, 3.4, 2.6, false, hexes(0xffc2d6, 0xff9dbd, 0xffe1ea)},
}

// region returns the pixels of the field within a distance of the letters.
func (p *plan) region(by float32) (x0, y0, x1, y1 float32) {
	ink := p.letters.ink.Sub(p.field.rect.Min)
	return float32(ink.Min.X) - by, float32(ink.Min.Y) - by, float32(ink.Max.X) + by, float32(ink.Max.Y) + by
}

func (p *plan) lineHeight() float32 {
	return max(p.size.Height/float32(p.letters.lines)*p.scale, 1)
}

func (p *plan) particles(r *Renderer, e Particles) step {
	f, h := p.field, &habits[e.Grain]
	size, reach := e.Size*p.scale, e.Reach*p.scale
	if e.Inner {
		reach = 0
	}
	x0, y0, x1, y1 := p.region(max(reach, size))
	many := h.many * e.Amount * (x1 - x0) * (y1 - y0) / (max(p.lineHeight(), size) * size)
	if e.Inner {
		many *= 2 // most of them are not in a letter
	}
	s := &swarm{all: r.sprites(int(min(many, mostGrains)) + 1), light: h.light, hard: f.hard}
	p.after = append(p.after, func() { s.release(r) })
	colors := make([]pixel, 0, len(e.Paint.Colors)+len(h.colors))
	for _, c := range e.Paint.Colors {
		colors = append(colors, premultiply(cleanColor(c)))
	}
	if len(colors) == 0 {
		for _, c := range h.colors {
			colors = append(colors, premultiply(c))
		}
	}
	now := p.now * float64(e.Speed)
	air := air{plan: p, x0: x0, y0: y0, x1: x1, y1: y1, size: size, reach: max(reach, 1), inner: e.Inner}
	parallel(len(s.all), 64, func(from, to int) {
		for i := from; i < to; i++ {
			seed := hash(e.Seed, low(i), 7)
			life := h.life + h.more*hashUnit(seed, 1)
			turns := now/float64(life) + float64(hashUnit(seed, 2))
			cycle := math.Floor(turns)
			born := hash(seed, low64(cycle), 5)
			q := &s.all[i]
			*q = sprite{cos: 1, cover: 1, color: colors[hash(born, 3, 0)%low(len(colors))]}
			air.grain(q, e.Grain, born, float32(turns-cycle), float32(turns-cycle)*life)
			if f.hard {
				q.x, q.y = whole(q.x), whole(q.y)
			}
		}
	})
	s.sort(r, f.h)
	snow := p.snowcap(r, e, size, &colors[0])
	return func(c *canvas, y int) {
		if snow != nil {
			snow(c, y)
		}
		s.row(c, y, e.Inner)
	}
}

// air is where grains fly.
type air struct {
	*plan
	x0, y0, x1, y1 float32
	size, reach    float32
	inner          bool
}

// inside returns how far a place is in the air, from 0 at its border to 1.
func (a *air) inside(x, y float32) float32 {
	edge := min(0.3*a.reach+a.size, (a.y1-a.y0)/4)
	d := min(x-a.x0, a.x1-x, y-a.y0, a.y1-y)
	return smooth(d / max(edge, 1))
}

// grain sets a sprite to what it is at a part of its life, after some seconds.
func (a *air) grain(s *sprite, kind Grain, seed uint32, at, sec float32) { //nolint:funlen // loops over pixels or grains, where calls cost too much
	u := func(n uint32) float32 { return hashUnit(seed, 100+n) }
	swing := func(n uint32, rate float32) float32 {
		return float32(math.Sin(2 * math.Pi * float64(u(n)+sec*rate)))
	}
	turn := func(radians float64) {
		sin, cos := math.Sincos(radians)
		s.cos, s.sin = float32(cos), float32(sin)
	}
	size := a.size * (0.55 + 0.75*u(0)*u(1))
	anywhere := func() { s.x, s.y = lerp(a.x0, a.x1, u(2)), lerp(a.y0, a.y1, u(3)) }
	// Things that fall or rise cross the air once in their life.
	cross := func(up bool) {
		s.x = lerp(a.x0, a.x1, u(2))
		if s.y = lerp(a.y0, a.y1, at); up {
			s.y = lerp(a.y1, a.y0, at)
		}
	}
	switch kind {
	case Sparkles:
		p, ok := a.letters.spot(seed, a.poses, a.inner)
		if !ok {
			s.cover = 0
			return
		}
		out := u(4) * u(4) * a.reach * 0.8
		s.x, s.y = p.x-float32(a.field.rect.Min.X)+p.nx*out-0.5, p.y-float32(a.field.rect.Min.Y)+p.ny*out-0.5
		// It lights up fast and goes out slowly.
		k := smooth(min(at/0.3, (1-at)/0.7))
		s.shape, s.a, s.heat = star, size*(0.35+1.15*k), 1
		s.b = max(0.13*s.a, 0.55)
		s.cover = min(k*1.4, 1) * visible(a.poses, p.letter)
		turn(0.35 * float64(u(5)-0.5) * float64(1+at))
		s.r = s.a
	case Sparks:
		p, ok := a.letters.spot(seed, a.poses, a.inner)
		if !ok {
			s.cover = 0
			return
		}
		rise := (0.35 + 0.65*u(4)) * a.reach
		side := (u(5) - 0.5 + p.nx*0.35) * a.reach * 0.6
		ease := 1 - (1-at)*(1-at)
		sway := swing(6, 1.1) * 0.06 * a.reach * at
		s.x = p.x - float32(a.field.rect.Min.X) + side*ease + sway
		s.y = p.y - float32(a.field.rect.Min.Y) - rise*ease
		turn(math.Atan2(float64(-rise*(1-at)-0.1), float64(side*(1-at)+0.01)))
		s.shape, s.b = streak, max(size*0.34, 0.6)
		s.a = s.b + size*1.5*(1-at)
		s.heat = (1 - at) * (1 - at)
		s.cover = (1 - at*at*at) * visible(a.poses, p.letter) * (0.7 + 0.3*swing(7, 7))
		s.r = s.a + s.b + 1
	case Snow:
		cross(false)
		s.x += swing(4, 0.22)*1.6*a.size + swing(5, 0.5)*0.5*a.size
		s.shape, s.a, s.b = disc, size*0.42, size*0.16
		if size*0.6 > 4 {
			s.shape, s.a, s.b = flake, size*0.62, max(size*0.055, 0.5)
			turn(float64(u(6)*6 + sec*(u(7)-0.5)))
		}
		s.cover = a.inside(s.x, s.y) * (0.55 + 0.45*u(8))
		s.r = s.a + s.b + 1
	case Confetti:
		cross(false)
		s.x += swing(4, 0.45) * 1.8 * a.size
		// It shows its sides as it turns, and one of them is darker.
		face := float32(math.Cos(2 * math.Pi * float64(u(5)+sec*(0.7+0.9*u(6)))))
		s.shape, s.a, s.b = paper, size*0.62, max(size*0.38*abs(face), 0.35)
		turn(float64(u(7)*6.3 + sec*(u(8)-0.5)*5))
		k := 0.84 + 0.16*face
		for i := range 3 {
			s.color[i] *= k
		}
		s.cover = a.inside(s.x, s.y)
		s.r = s.a + s.b + 1
	case Bubbles:
		cross(true)
		s.x += swing(4, 0.5) * 0.5 * a.size
		s.shape, s.a = bubble, size*0.7*(0.6+0.4*smooth(at*3))
		s.cover = a.inside(s.x, s.y)
		// It bursts before it leaves.
		if end := 0.65 + 0.3*u(5); at > end {
			k := (at - end) / 0.04
			s.a *= 1 + 0.35*min(k, 1)
			s.cover *= max(1-k, 0)
		}
		s.b = max(s.a*0.09, 0.45)
		s.r = s.a + s.b + 1
	case Dust:
		anywhere()
		s.x += swing(4, 0.11)*1.5*a.size + (at-0.5)*(u(5)-0.5)*5*a.size
		s.y += swing(6, 0.09)*1.5*a.size - (at-0.5)*u(7)*3*a.size
		s.shape, s.a, s.b = disc, size*0.24, size*0.24
		s.cover = smooth(min(at, 1-at)*4) * (0.65 + 0.35*swing(8, 0.6)) * a.inside(s.x, s.y)
		s.r = s.a + s.b + 1
	default:
		cross(false)
		sway := swing(4, 0.3)
		s.x += sway * 2.6 * a.size
		s.y += float32(math.Cos(4*math.Pi*float64(u(4)+sec*0.3))) * 0.35 * a.size
		lean := float32(math.Cos(2 * math.Pi * float64(u(4)+sec*0.3)))
		s.shape, s.a, s.b = petal, size*0.72, max(size*0.44*(0.45+0.55*abs(swing(5, 0.35))), 0.5)
		turn(float64(u(6))*6.3 + float64(lean)*0.9)
		s.cover = a.inside(s.x, s.y)
		s.r = s.a + s.b + 1
	}
}

// snowcap returns a step for the snow that lies on the letters, or nil if it
// does not snow on them.
func (p *plan) snowcap(r *Renderer, e Particles, size float32, color *pixel) step {
	if e.Grain != Snow || e.Inner {
		return nil
	}
	f := p.field
	high := size * (0.5 + e.Amount)
	key := layerKey{kind: snowLayer, a: [2]float32{size, e.Amount}, b: seedKey(e.Seed)}
	data := r.layer(key, f.w*f.h, func(data []float32) {
		f.addSlopes(r, true)
		p.pile(data, high, size, e.Seed)
	})
	return func(c *canvas, y int) {
		below := data[min(y+1, f.h-1)*f.w:]
		for x, a := range data[y*f.w : (y+1)*f.w] {
			if a <= 0 {
				continue
			}
			// It is a little darker at its foot.
			snow := *color
			if k := 1 - 0.12*(1-below[x]) - 0.05; !f.hard {
				snow[0] *= k
				snow[1] *= k
			}
			c.row[x].over(&snow, a)
		}
	}
}

// pile fills data with snow on all that is open to the sky.
func (p *plan) pile(data []float32, high, size float32, seed uint32) {
	f := p.field
	lump := 2.6 * size
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		for i := from * f.w; i < to*f.w; i++ {
			d := f.dist[i]
			data[i] = 0
			if d < -high-1 || d > high || f.slopeY[i] < 0.3 && d < 0 || f.slopeY[i] < 0.1 {
				continue
			}
			x, y := float32(f.rect.Min.X+i%f.w), float32(f.rect.Min.Y+i/f.w)
			n := 0.5 + 0.6*noise(x/lump, y/(3*lump), 0, seed)
			flat := smooth((f.slopeY[i] - 0.35) / 0.5)
			// It hangs over the edge a little.
			top := high * flat * n
			a := f.band(top+d, 0) * f.band(0.35*top-d, 0)
			if f.alpha != nil {
				a *= f.alpha[f.near[i]]
			}
			if data[i] = a * smooth(top*2); f.hard {
				data[i] = whole(data[i])
			}
		}
	})
}

// seedKey returns a seed as a part of a [layerKey]. No part is NaN.
func seedKey(seed uint32) [2]float32 {
	return [2]float32{float32(seed & 0xffff), float32(seed >> 16)}
}

// veil hides what is painted so far behind grains.
func (p *plan) veil(r *Renderer, e Veil) step { //nolint:gocognit // loops over pixels or grains, where calls cost too much
	f := p.field
	size := e.Size * p.scale
	reach := veilReach * size
	patches := 14 * size
	soft := float32(0.35)
	shown := func(x, y float32) float32 {
		if e.Amount >= 1 {
			return 0
		}
		n := clouds(x/patches, y/patches, &drift{}, e.Seed*5+11)
		return smooth(((1-e.Amount)*(1+soft) - n) / soft)
	}
	var hide []float32
	if e.Amount < 1 {
		hide = r.layer(layerKey{kind: veilLayer, a: [2]float32{patches, e.Amount}, b: seedKey(e.Seed)}, f.w*f.h, func(data []float32) {
			parallel(f.h, rowGrain(f.w), func(from, to int) {
				for i := from * f.w; i < to*f.w; i++ {
					data[i] = shown(float32(f.rect.Min.X+i%f.w)+0.5, float32(f.rect.Min.Y+i/f.w)+0.5)
				}
			})
		})
	}
	x0, y0, x1, y1 := p.region(reach)
	// One grain for each cell of a grid.
	cell := 1.7 * size
	cell = max(cell, float32(math.Sqrt(float64((x1-x0)*(y1-y0)/(1<<15)))))
	columns, rows := int((x1-x0)/cell)+1, int((y1-y0)/cell)+1
	s := &swarm{all: r.sprites(columns * rows), hard: f.hard}
	p.after = append(p.after, func() { s.release(r) })
	paint := p.shader(e.Paint, false)
	now := p.now * float64(e.Speed)
	parallel(rows, 4, func(from, to int) {
		var way [1]float32
		for i := from * columns; i < to*columns; i++ {
			q := &s.all[i]
			*q = sprite{cos: 1}
			seed := hash(e.Seed, low(i), 17)
			life := 0.7 + 0.9*hashUnit(seed, 1)
			turns := now/float64(life) + float64(hashUnit(seed, 2))
			cycle := math.Floor(turns)
			at := float32(turns - cycle)
			born := hash(seed, low64(cycle), 5)
			// It flies a little way in its life.
			angle := 2 * math.Pi * float64(hashUnit(born, 3))
			sin, cos := math.Sincos(angle)
			far := (at - 0.5) * 1.6 * cell
			x := x0 + (float32(i%columns)+hashUnit(born, 4))*cell + float32(cos)*far
			y := y0 + (float32(i/columns)+hashUnit(born, 5))*cell + float32(sin)*far
			ix, iy := floor(x), floor(y)
			if ix < 0 || iy < 0 || ix >= f.w || iy >= f.h {
				continue
			}
			// Thick at the letters, and thin further away.
			thick := smooth(1 + f.dist[iy*f.w+ix]/reach)
			if hide != nil {
				thick *= 1 - hide[iy*f.w+ix]
			}
			if thick < 0.05 || hashUnit(born, 6) > 0.25+thick {
				continue
			}
			k := smooth(min(at, 1-at) * 3)
			paint.ways(way[:], f, ix, iy, 0, 0, func(int) float32 { return min(max(-f.dist[iy*f.w+ix]/reach, 0), 1) })
			q.x, q.y = x, y
			q.a = size * (0.26 + 0.34*hashUnit(born, 7)*hashUnit(born, 8)) * (0.5 + 0.5*k)
			q.color = *paint.color4(way[0])
			q.cover = k * (0.35 + 0.65*hashUnit(born, 9)) * min(thick*1.5, 1)
			if f.hard {
				q.a = max(q.a, 0.6)
				q.x, q.y = float32(ix), float32(iy)
			}
			q.r = q.a + 1
		}
	})
	s.sort(r, f.h)
	return func(c *canvas, y int) {
		if hide == nil {
			clear(c.row)
		} else {
			for x, v := range hide[y*f.w : (y+1)*f.w] {
				if f.hard {
					v = f.band(v-0.5, 0)
				}
				c.row[x].scale(v)
			}
		}
		s.row(c, y, false)
	}
}

// veilReach is how far dust hides what is around the letters, in grains.
const veilReach = 8
