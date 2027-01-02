package textfx

import "math"

// snapshot is a picture of all that has been painted so far, as large as the
// field, for effects that must look at other rows.
type snapshot struct {
	data  []pixel
	w, h  int
	spans []span // of each row that has anything, and 0, 0 for an empty one
}

// snapshot paints the steps so far, and starts anew with none.
func (p *plan) snapshot(r *Renderer) *snapshot {
	f := p.field
	s := &snapshot{data: r.pixels(f.w * f.h), w: f.w, h: f.h, spans: make([]span, f.h)}
	r.eachRow(f.w, f.h, rowGrain(f.w), func(c *canvas, y int) {
		p.run(c, y, len(p.steps))
		row := s.data[y*f.w : (y+1)*f.w]
		copy(row, c.row)
		from, to := 0, f.w
		for from < to && row[from][3] <= 0 {
			from++
		}
		for to > from && row[to-1][3] <= 0 {
			to--
		}
		if to > from {
			s.spans[y] = span{from, to}
		}
	})
	// Nothing needs what the steps were made of any more.
	p.release()
	p.steps = p.steps[:0]
	p.after = append(p.after, func() { r.freePixels(s.data) })
	return s
}

// at returns the bilinear value at a place, and nothing outside.
func (s *snapshot) at(x, y float32) (out pixel) {
	ix, iy := floor(x), floor(y)
	fx, fy := x-float32(ix), y-float32(iy)
	for i := range 4 {
		px, py := ix+i&1, iy+i>>1
		if px < 0 || py < 0 || px >= s.w || py >= s.h {
			continue
		}
		k := [2]float32{1 - fx, fx}[i&1] * [2]float32{1 - fy, fy}[i>>1]
		out.add(&s.data[py*s.w+px], k)
	}
	return out
}

// echoed is one of the copies of an [Echo].
type echoed struct {
	x, y  float32 // how far it is away
	by    float32 // 1 over how large it is
	part  float32 // how much of it is there
	color pixel   // if it is not in its own
}

func (e Echo) copies(now float64) []echoed {
	phase := now * float64(e.Speed)
	phase -= math.Floor(phase)
	var out []echoed
	for i := range e.Count + 1 {
		k, part := float32(i), float32(1)
		if e.Speed != 0 {
			// The first comes out of the text, and the last one goes away.
			k += float32(phase)
			if i == 0 {
				part = float32(phase)
			}
			if i == e.Count {
				part = 1 - float32(phase)
			}
		}
		part *= float32(math.Pow(float64(1-e.Fade), float64(k)))
		if k == 0 || part < 1.0/512 {
			continue
		}
		size := math.Pow(1+float64(e.Grow)/100, float64(k))
		out = append(out, echoed{x: k * e.X, y: k * e.Y, by: float32(1 / min(max(size, 1e-3), 1e3)), part: part})
		out[len(out)-1].color[3] = min(k/float32(e.Count), 1) // for now where its color is
	}
	return out
}

func (p *plan) echo(r *Renderer, e Echo) step { //nolint:gocognit // loops over pixels or grains, where calls cost too much
	s := p.snapshot(r)
	f := p.field
	copies := e.copies(p.now)
	tinted := len(e.Paint.Colors) > 0
	paint := p.shader(e.Paint, false)
	for i := range copies {
		c := &copies[i]
		c.x, c.y = c.x*p.scale, c.y*p.scale
		if f.hard {
			c.x, c.y = whole(c.x), whole(c.y)
		}
		c.color = *paint.color4(c.color[3])
	}
	middle := middleOf(p.letters.ink.Sub(f.rect.Min))
	return func(c *canvas, y int) {
		copy(c.row, s.data[y*f.w:(y+1)*f.w])
		for i := range copies {
			e := &copies[i]
			// Where the copy is in this row, at most.
			v := (float32(y)+0.5-middle[1]-e.y)*e.by + middle[1] - 0.5
			from, to := f.w, 0
			for _, j := range [2]int{floor(v), floor(v) + 1} {
				if j >= 0 && j < f.h && s.spans[j].to > 0 {
					from, to = min(from, s.spans[j].from), max(to, s.spans[j].to)
				}
			}
			if from >= to {
				continue
			}
			place := func(u int) float32 { return (float32(u)+0.5-middle[0])/e.by + middle[0] - 0.5 + e.x }
			from, to = max(floor(place(from-1)), 0), min(floor(place(to))+2, f.w)
			for x := from; x < to; x++ {
				px := &c.row[x]
				free := (1 - px[3]) * e.part
				if free <= 0 {
					continue
				}
				u := (float32(x)+0.5-middle[0]-e.x)*e.by + middle[0] - 0.5
				var below pixel
				if f.hard {
					below = s.nearest(u, v)
				} else {
					below = s.at(u, v)
				}
				if tinted {
					a := below[3]
					below = e.color
					below.scale(a)
				}
				px.add(&below, free)
			}
		}
	}
}

func (s *snapshot) nearest(x, y float32) pixel {
	ix, iy := floor(x+0.5), floor(y+0.5)
	if ix < 0 || iy < 0 || ix >= s.w || iy >= s.h {
		return pixel{}
	}
	return s.data[iy*s.w+ix]
}

func (p *plan) pixelate(r *Renderer, e Pixelate) step {
	s := p.snapshot(r)
	f := p.field
	// Squares begin at the corner of the text, with a whole pixel of the display.
	size := max(floor(e.Size*p.scale/float32(p.fine)+0.5), 1) * p.fine
	first := func(v int) int { return int(math.Floor(float64(v) / float64(size))) }
	x0, y0 := first(f.rect.Min.X), first(f.rect.Min.Y)
	columns, rows := first(f.rect.Max.X-1)-x0+1, first(f.rect.Max.Y-1)-y0+1
	squares := r.pixels(columns * rows)
	p.after = append(p.after, func() { r.freePixels(squares) })
	part := 1 / float32(size*size)
	parallel(rows, rowGrain(f.w*size), func(from, to int) {
		for j := from; j < to; j++ {
			row := squares[j*columns : (j+1)*columns]
			clear(row)
			top := (y0+j)*size - f.rect.Min.Y
			for y := max(top, 0); y < min(top+size, f.h); y++ {
				for x := s.spans[y].from; x < s.spans[y].to; x++ {
					row[(x+f.rect.Min.X-x0*size)/size].add(&s.data[y*f.w+x], part)
				}
			}
			if e.Hard || f.hard {
				for i := range row {
					row[i].harden()
				}
			}
		}
	})
	return func(c *canvas, y int) {
		row := squares[((y+f.rect.Min.Y)-y0*size)/size*columns:]
		at := f.rect.Min.X - x0*size
		for x := range c.row {
			c.row[x] = row[(x+at)/size]
		}
	}
}

// harden makes a color opaque, or nothing if it covers less than half.
func (p *pixel) harden() {
	if p[3] < 0.5 {
		*p = pixel{}
		return
	}
	p.scale(1 / p[3])
}
