package textfx

import (
	"image"
	"math"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// across returns the first and the last place of a rectangle along a direction.
func across(r image.Rectangle, dx, dy float32) (lo, hi float32) {
	lo, hi = math.MaxFloat32, -math.MaxFloat32
	for i := range 4 {
		x, y := r.Min.X, r.Min.Y
		if i&1 != 0 {
			x = r.Max.X
		}
		if i&2 != 0 {
			y = r.Max.Y
		}
		v := float32(x)*dx + float32(y)*dy
		lo, hi = min(lo, v), max(hi, v)
	}
	return lo, hi
}

// fronts returns how far a [Wipe] is in each line of the text, or in all of it
// if there is only one number.
func (p *plan) fronts(e Wipe, dx, dy, soft float32) []float32 {
	front := func(r image.Rectangle, amount float32) float32 {
		lo, hi := across(r, dx, dy)
		return lerp(lo-soft-1, hi+soft+1, amount)
	}
	l := p.letters
	if !e.ByLine || l.lines == 1 {
		return []float32{front(l.ink, e.Amount)}
	}
	ink := make([]image.Rectangle, l.lines)
	for i := range l.glyphs {
		g := &l.glyphs[i]
		ink[g.line] = ink[g.line].Union(g.ink)
	}
	var all float32
	long := make([]float32, l.lines)
	for i, r := range ink {
		lo, hi := across(r, dx, dy)
		long[i] = hi - lo
		all += long[i]
	}
	out := make([]float32, l.lines)
	left := e.Amount * all
	for i, r := range ink {
		out[i] = front(r, min(max(left/max(long[i], 1e-3), 0), 1))
		left -= long[i]
	}
	if e.Amount >= 1 {
		for i, r := range ink {
			out[i] = front(r, 1)
		}
	}
	return out
}

func (p *plan) wipe(r *Renderer, e Wipe) step {
	f, s := p.field, p.faceShader(r, e.Paint)
	dx, dy := direction(e.Angle)
	soft := e.Soft * p.scale / 2
	lines := p.fronts(e, dx, dy, soft)
	// For each letter how far a pixel is behind the front.
	whole := affine{-dx, -dy, 0, 0, 0, 0}
	places := make([]affine, len(p.letters.glyphs))
	for i := range places {
		g := &p.letters.glyphs[i]
		places[i] = whole
		if p.poses != nil {
			if back, ok := p.poses[i].back(g); ok {
				places[i] = whole.before(back)
			}
		}
		places[i][2] += lines[min(g.line, len(lines)-1)]
	}
	return func(c *canvas, y int) {
		near := f.near[y*f.w : (y+1)*f.w]
		py := float32(f.rect.Min.Y+y) + 0.5
		for _, sp := range f.spans[y] {
			way := c.way[sp.from:sp.to]
			s.ways(way, f, sp.from, y, 0, 0, s.inwards(y))
			for i := range way {
				x := sp.from + i
				d, _ := places[near[x]].at(float32(f.rect.Min.X+x)+0.5, py)
				if a := f.band(d, soft); a > 0 {
					c.face[x].over(s.color4(way[i]), a)
				}
			}
		}
	}
}

// water is the paint of a [Liquid] without colors.
var water = Paint{Angle: 90, Colors: hexes(0x5fd0ff, 0x1f8cf0, 0x0b3fa8)}

// swell is how high the surface of a liquid stands at each column.
func (p *plan) swell(e Liquid, seed uint32, lift float32) []float32 {
	ink, f := p.letters.ink, p.field
	high := float32(ink.Dy()) / float32(p.letters.lines)
	// Almost empty and almost full it gets calm.
	calm := smooth(min(e.Level, 1-e.Level) * 12)
	wave := e.Wave * p.scale * calm
	// Empty and full leave room for soft edges.
	room := 0.5 + 0.01*high
	level := lerp(float32(ink.Max.Y)+room, float32(ink.Min.Y)-room-2*e.Foam*p.scale, e.Level) - float32(f.rect.Min.Y) - lift*calm
	now := p.now * float64(e.Speed)
	out := make([]float32, f.w)
	type one struct{ long, high, rate float64 }
	waves := [3]one{{2.1, 0.55, 0.45}, {1.15, 0.3, -0.62}, {0.52, 0.15, 1.1}}
	for x := range out {
		var sum float64
		at := float64(x + f.rect.Min.X)
		for i, w := range waves {
			turn := at/(w.long*float64(high)) - now*w.rate + float64(hashUnit(seed, uint32(i)))
			s := math.Sin(2 * math.Pi * (turn - math.Floor(turn)))
			// Crests are narrower than what is between them.
			sum += w.high * (s + 0.25*(s*s-0.5))
		}
		out[x] = level - float32(sum)*wave
	}
	return out
}

func (p *plan) liquid(r *Renderer, e Liquid) step { //nolint:gocognit // loops over pixels or grains, where calls cost too much
	if len(e.Paint.Colors) == 0 {
		speed := e.Paint.Speed
		e.Paint = water
		e.Paint.Speed = speed
	}
	f, s := p.field, p.faceShader(r, e.Paint)
	front := p.swell(e, 3, 0)
	back := p.swell(e, 8, 0.7*e.Wave*p.scale)
	foam := e.Foam * p.scale
	climb := 0.02 * p.lineHeight() // how high it climbs at a wall
	if e.Level >= 1 || f.hard {
		climb = 0
	}
	white := premultiply(widget.RGBA(1, 1, 1, 0.9))
	return func(c *canvas, y int) {
		dist := f.dist[y*f.w : (y+1)*f.w]
		for _, sp := range f.spans[y] {
			way := c.way[sp.from:sp.to]
			s.ways(way, f, sp.from, y, 0, 0, s.inwards(y))
			for i := range way {
				x := sp.from + i
				var up float32
				if climb > 0 && dist[x] < 4*climb {
					up = climb * exp(-max(dist[x], 0)/climb)
				}
				face := &c.face[x]
				in, behind := float32(y)-front[x]+up, float32(y)-back[x]+up
				a := f.band(in, 0)
				if b := f.band(behind, 0); b > 0 && a < 1 {
					// The wave at the far side is thinner.
					face.over(s.color4(way[i]), b*0.5)
				}
				if a <= 0 {
					continue
				}
				face.over(s.color4(way[i]), a)
				if foam > 0 && in < foam*2+1 {
					// A bright rim that runs out into the liquid.
					k := f.band(foam-in, 0)
					if !f.hard {
						k = max(k*0.85, 0.35*smooth(1-in/(2*foam)))
					}
					face.over(&white, k*a)
				}
			}
		}
	}
}
