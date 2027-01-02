package textfx

import "math"

// How the time of a [Trace] is shared out.
const (
	traceOverlap = 2.2  // how many letters are drawn together with one
	traceFill    = 0.24 // of the time of the pen, until a letter is full
	traceAtOnce  = 0.8  // how much of a letter fills at once when its line is done
)

// crack is a side of a pixel that the pen goes along, with the letter to its
// right: 0 goes right along the top of the pixel, 1 down, 2 left and 3 up.
type crack struct{ x, y, way int }

var ways = [4][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}

// next returns the crack after one of a loop.
func (c crack) next(in func(x, y int) bool) crack {
	d := ways[c.way]
	right := ways[(c.way+3)%4] // what is to the left of the way
	ahead := crack{c.x + d[0], c.y + d[1], c.way}
	if in(ahead.x+right[0], ahead.y+right[1]) && in(ahead.x, ahead.y) {
		return crack{ahead.x + right[0], ahead.y + right[1], (c.way + 3) % 4}
	}
	if in(ahead.x, ahead.y) {
		return ahead
	}
	return crack{c.x, c.y, (c.way + 1) % 4}
}

// loop is a closed line around a letter or a hole in it.
type loop struct {
	letter int32
	cracks []crack
	long   float32
}

// loops follows the edge of everything that is covered by half.
func (f *field) loops() []loop {
	in := func(x, y int) bool { return x >= 0 && y >= 0 && x < f.w && y < f.h && f.cover[y*f.w+x] >= 0.5 }
	seen := make([]uint8, f.w*f.h)
	var all []loop
	for y, spans := range f.spans {
		for _, s := range spans {
			for x := s.from; x < s.to; x++ {
				for way := range 4 {
					out := ways[(way+3)%4]
					if !in(x, y) || in(x+out[0], y+out[1]) || seen[y*f.w+x]&(1<<way) != 0 {
						continue
					}
					l := loop{letter: f.near[y*f.w+x]}
					c := crack{x, y, way}
					for seen[c.y*f.w+c.x]&(1<<c.way) == 0 {
						seen[c.y*f.w+c.x] |= 1 << c.way
						l.cracks = append(l.cracks, c)
						next := c.next(in)
						if next.way == c.way {
							l.long++
						} else {
							l.long += math.Sqrt2 / 2
						}
						c = next
					}
					all = append(all, l)
				}
			}
		}
	}
	return all
}

// timeTrace writes when the pen comes by the nearest edge of each pixel, from 0
// to 1, and behind that when it is done with each letter.
func (p *plan) timeTrace(r *Renderer, data []float32) {
	f := p.field
	clear(data)
	if f.edge == nil || len(f.edges) == 0 {
		return
	}
	loops := f.loops()
	// How long each letter takes. The pen is faster on a long way.
	long := make([]float32, len(p.letters.glyphs))
	for _, l := range loops {
		long[l.letter] += l.long
	}
	start, time := make([]float32, len(long)), make([]float32, len(long))
	var all float32
	for i, l := range long {
		start[i], time[i] = all, float32(math.Sqrt(float64(l)))*(1+traceOverlap)
		all += float32(math.Sqrt(float64(l)))
	}
	var end float32
	for i := range start {
		end = max(end, start[i]+time[i])
	}
	data, ends := data[:f.w*f.h], data[f.w*f.h:]
	for i := range start {
		ends[i] = (start[i] + time[i]) / max(end, 1e-3)
	}
	mark := r.floats(len(data))
	defer r.free(mark)
	for i := range mark {
		mark[i] = -1
	}
	done := make([]float32, len(long))
	for _, l := range loops {
		for i, c := range l.cracks {
			// The pen starts and ends a letter slowly.
			k := (done[l.letter] + l.long*(float32(i)+0.5)/float32(len(l.cracks))) / max(long[l.letter], 1e-3)
			k = lerp(k, smooth(k), 0.6)
			when := (start[l.letter] + time[l.letter]*k) / max(end, 1e-3)
			out := ways[(c.way+3)%4]
			for _, at := range [2][2]int{{c.x, c.y}, {c.x + out[0], c.y + out[1]}} {
				if at[0] >= 0 && at[1] >= 0 && at[0] < f.w && at[1] < f.h {
					if m := &mark[at[1]*f.w+at[0]]; *m < 0 {
						*m = when
					}
				}
			}
		}
		done[l.letter] += l.long
	}
	// Each piece of the outline takes the time of the line next to it.
	when := make([]float32, len(f.edges))
	for i := range when {
		e := &f.edges[i]
		when[i] = max(f.around(mark, int(e.x), int(e.y)), 0)
	}
	parallel(f.h, rowGrain(f.w), func(from, to int) {
		for i := from * f.w; i < to*f.w; i++ {
			data[i] = when[f.edge[i]]
		}
	})
}

// around returns the value of a mark at a pixel, or next to it, or -1.
func (f *field) around(mark []float32, x, y int) float32 {
	if v := mark[y*f.w+x]; v >= 0 {
		return v
	}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if u, v := x+dx, y+dy; u >= 0 && v >= 0 && u < f.w && v < f.h && mark[v*f.w+u] >= 0 {
				return mark[v*f.w+u]
			}
		}
	}
	return -1
}

func (p *plan) trace(r *Renderer, e Trace) step {
	if e.Amount <= 0 {
		return func(c *canvas, _ int) { clear(c.row) }
	}
	if e.Amount >= 1 {
		return func(*canvas, int) {}
	}
	f, s := p.field, p.shader(e.Paint, true)
	data := r.layer(layerKey{kind: traceLayer}, f.w*f.h+len(p.letters.glyphs), func(data []float32) { p.timeTrace(r, data) })
	ends := data[f.w*f.h:]
	now := e.Amount * (1 + traceFill)
	half := e.Width * p.scale / 2
	return func(c *canvas, y int) {
		when, dist, near := data[y*f.w:(y+1)*f.w], f.dist[y*f.w:(y+1)*f.w], f.near[y*f.w:(y+1)*f.w]
		s.ways(c.way, f, 0, y, 0, 0, func(x int) float32 { return min(max((now-when[x])*6, 0), 1) })
		for x := range c.row {
			age := now - when[x]
			full := smooth((now - lerp(when[x], ends[near[x]], traceAtOnce)) / traceFill)
			if f.hard {
				full = f.band(full-0.5, 0)
			}
			px := &c.row[x]
			px.scale(full)
			if age <= 0 || half <= 0 || full >= 1 || abs(dist[x]) > half+1 {
				continue
			}
			a := f.band(half-abs(dist[x]), 0) * (1 - full) * min(age*300, 1)
			if f.hard {
				a = f.band(a-0.5, 0)
			}
			if f.alpha != nil {
				a *= f.alpha[near[x]]
			}
			px.over(s.color4(c.way[x]), a)
		}
	}
}
