package textfx

import "math"

// fire is the paint of a [Flame] without colors, from the letters to the tips.
var fire = Paint{Colors: hexes(0xffe27a, 0xffae2b, 0xff6a10, 0xe02c08, 0x8a1004), Stops: []float32{0, 0.25, 0.5, 0.76, 1}}

// hearth is the air above the letters, in cells of some pixels.
type hearth struct {
	step   int // pixels of a cell, both ways
	x0, y0 int // the first cell, counted from the corner of the text
	w, h   int
	height float32 // of the flames in cells
}

func (p *plan) newHearth(height float32) hearth {
	f := p.field
	step := min(max(floor(height/18+0.5), 1), 16)
	first := func(v int) int { return int(math.Floor(float64(v) / float64(step))) }
	h := hearth{step: step, x0: first(f.rect.Min.X), y0: first(f.rect.Min.Y), height: max(height/float32(step), 1)}
	h.w, h.h = first(f.rect.Max.X-1)-h.x0+2, first(f.rect.Max.Y-1)-h.y0+2
	return h
}

// warm writes how near the letters below a cell are: 1 in a letter, and 0 where
// the flames end.
func (p *plan) warm(h hearth, data []float32) {
	f := p.field
	clear(data)
	part := 1 / float32(h.step*h.step)
	for y, spans := range f.spans {
		row := data[(y+f.rect.Min.Y-h.y0*h.step)/h.step*h.w:]
		for _, s := range spans {
			for x := s.from; x < s.to; x++ {
				a := f.cover[y*f.w+x] * part
				if f.alpha != nil {
					a *= f.alpha[f.near[y*f.w+x]]
				}
				row[(x+f.rect.Min.X-h.x0*h.step)/h.step] += a
			}
		}
	}
	less := 1 / h.height
	for y := h.h - 2; y >= 0; y-- {
		row, below := data[y*h.w:(y+1)*h.w], data[(y+1)*h.w:(y+2)*h.w]
		for x := range row {
			l, r := below[max(x-1, 0)], below[min(x+1, h.w-1)]
			// Flames run together as they rise.
			row[x] = max(row[x], 0.6*below[x]+0.2*(l+r)-less)
		}
	}
}

func (p *plan) flame(r *Renderer, e Flame, filled bool) step { //nolint:gocognit // loops over pixels or grains, where calls cost too much
	if len(e.Paint.Colors) == 0 {
		speed := e.Paint.Speed
		e.Paint = fire
		e.Paint.Speed = speed
	}
	e.Paint.Kind, e.Paint.PerLetter = Contour, false
	f, s := p.field, p.shader(e.Paint, false)
	h := p.newHearth(e.Height * p.scale)
	base := r.layer(layerKey{kind: flameLayer, a: [2]float32{e.Height * p.scale}}, h.w*h.h, func(data []float32) { p.warm(h, data) })
	burn := r.floats(h.w * h.h)
	p.after = append(p.after, func() { r.free(burn) })
	now := p.now * float64(e.Speed)
	rise := func(rate float64) (int, float32) {
		turns := now * rate
		whole := math.Floor(turns)
		return int(whole), float32(turns - whole)
	}
	slow, slowRest := rise(1.5)
	fast, fastRest := rise(3.1)
	parallel(h.h, rowGrain(h.w*4), func(from, to int) {
		for y := from; y < to; y++ {
			v := float32(y+h.y0) / h.height
			for x := range h.w {
				i := y*h.w + x
				b := base[i]
				if b <= 0 {
					burn[i] = 0
					continue
				}
				u := float32(x+h.x0) / h.height
				// Wide tongues that lean, and small ones in them. Noise moves along
				// its first axis, so that one is the height here.
				lean := noise(v*0.9+slowRest, u*1.1, -slow, e.Seed*7+3)
				u += lean * 0.5 * (1 - b)
				n := noise(v*1.15+slowRest, u*3.1, -slow, e.Seed*7+1) + 0.55*noise(v*2.4+fastRest, u*6.3, -fast, e.Seed*7+2)
				burn[i] = b*1.25 - 0.36 + n*(1.15-0.75*b)
			}
		}
	})
	by := 1 / float32(h.step)
	return func(c *canvas, y int) {
		letters := f.cover[y*f.w : (y+1)*f.w]
		v := (float32(y+f.rect.Min.Y)+0.5)*by - float32(h.y0) - 0.5
		iy := min(max(floor(v), 0), h.h-2)
		fy := min(max(v-float32(iy), 0), 1)
		above, below := burn[iy*h.w:(iy+1)*h.w], burn[(iy+1)*h.w:(iy+2)*h.w]
		at := float32(f.rect.Min.X)*by + 0.5*by - float32(h.x0) - 0.5
		for x := range c.row {
			if filled && letters[x] >= 1 {
				continue
			}
			u := at + float32(x)*by
			ix := min(max(int(u), 0), h.w-2)
			fx := min(max(u-float32(ix), 0), 1)
			a, b := above[ix]+(above[ix+1]-above[ix])*fx, below[ix]+(below[ix+1]-below[ix])*fx
			hot := min(a+(b-a)*fy, 1)
			if hot <= 0 {
				continue
			}
			cover := smooth(hot * 4)
			if f.hard {
				hot, cover = (float32(floor(hot*5))+0.5)/5, 1
			}
			color := *s.color4(1 - hot)
			if k := e.Heat * smooth((hot-0.45)*2.2) * color[3]; k > 0 {
				for j := range 3 {
					color[j] += (color[3] - color[j]) * k
				}
			}
			if filled {
				c.row[x].beside(&color, cover, letters[x])
			} else {
				c.row[x].over(&color, cover)
			}
		}
	}
}
