package textfx

import "math"

// blurSerial blurs the w x h pixels of buf, which is empty on the outside.
func blurSerial(buf []float32, w, h int, sigma float32) {
	serial := func(n, _ int, do func(from, to int)) { do(0, n) }
	blurWith(serial, buf, make([]float32, w*h), w, h, sigma)
}

// box is a box filter with soft ends, so that it has any variance. Three of
// them in a row are close to a Gaussian.
type box struct {
	r          int     // pixels with the full weight, on each side
	end, scale float32 // weight of the pixel after them, and of the whole
}

func newBox(sigma float32) box {
	v := float64(sigma) * float64(sigma) / 3
	r := math.Floor(0.5*math.Sqrt(12*v+1) - 0.5)
	end := (2*r + 1) * (r*(r+1) - 3*v) / (6 * (v - (r+1)*(r+1)))
	return box{int(r), float32(end), float32(1 / (2*r + 1 + 2*end))}
}

// blurWith blurs buf with the help of tmp, which has the same size. run is
// [parallel] or does the work on its own.
func blurWith(run func(n, grain int, do func(from, to int)), buf, tmp []float32, w, h int, sigma float32) {
	if sigma < 0.2 || w == 0 || h == 0 {
		return
	}
	b := newBox(sigma)
	run(h, rowGrain(w), func(from, to int) {
		pad := b.r + 2
		in, out := make([]float32, w+2*pad), make([]float32, w+2*pad)
		for y := from; y < to; y++ {
			row := buf[y*w : (y+1)*w]
			copy(in[pad:], row)
			b.line(out, in, pad, w)
			b.line(in, out, pad, w)
			b.line(out, in, pad, w)
			copy(row, out[pad:])
			clear(in)
			clear(out)
		}
	})
	const columns = 64
	run((w+columns-1)/columns, 1, func(from, to int) {
		for c := from; c < to; c++ {
			x0, x1 := c*columns, min((c+1)*columns, w)
			b.columns(tmp, buf, w, h, x0, x1)
			b.columns(buf, tmp, w, h, x0, x1)
			b.columns(tmp, buf, w, h, x0, x1)
			for y := range h {
				copy(buf[y*w+x0:y*w+x1], tmp[y*w+x0:y*w+x1])
			}
		}
	})
}

// line filters the w pixels after pad. What is around them counts as empty.
func (b box) line(out, in []float32, pad, w int) {
	var sum float32
	for x := pad; x <= pad+b.r && x < len(in); x++ {
		sum += in[x]
	}
	far := b.r + 1
	for x := pad; x < pad+w; x++ {
		next, last := in[x+far], in[x-far]
		out[x] = max((sum+b.end*(next+last))*b.scale, 0)
		sum += next - in[x-b.r]
	}
}

// columns filters the columns from x0 to x1 from top to bottom.
func (b box) columns(out, in []float32, w, h, x0, x1 int) {
	var sums [64]float32
	var none [64]float32
	n := x1 - x0
	row := func(y int) []float32 {
		if y < 0 || y >= h {
			return none[:n]
		}
		return in[y*w+x0 : y*w+x1]
	}
	sum := sums[:n]
	for y := 0; y <= b.r && y < h; y++ {
		for x, v := range row(y) {
			sum[x] += v
		}
	}
	for y := range h {
		next, last, leave := row(y+b.r+1), row(y-b.r-1), row(y-b.r)
		to := out[y*w+x0 : y*w+x1]
		next, last, leave, to = next[:len(sum)], last[:len(sum)], leave[:len(sum)], to[:len(sum)]
		for x, s := range sum {
			to[x] = max((s+b.end*(next[x]+last[x]))*b.scale, 0)
			sum[x] = s + next[x] - leave[x]
		}
	}
}

// blurred is a blur at a lower resolution, where a wide one costs little.
type blurred struct {
	data  []float32
	w, h  int
	step  float32 // pixels of the source for one of data
	shift float32 // where the middle of the first one is in the source
}

// newBlurred returns what a blur of w x h pixels needs, without its data.
func newBlurred(w, h int, sigma float32) blurred {
	step := 1
	for float32(step)*8 <= sigma && step < 64 {
		step *= 2
	}
	return blurred{w: (w + step - 1) / step, h: (h + step - 1) / step, step: float32(step), shift: float32(step-1) / 2}
}

// fill writes the blur of src to the data.
func (b *blurred) fill(r *Renderer, src []float32, w, h int, sigma float32) {
	step, lw, lh := int(b.step), b.w, b.h
	if step == 1 {
		copy(b.data, src)
	} else {
		share := 1 / float32(step*step)
		parallel(lh, rowGrain(w*step), func(from, to int) {
			for y := from; y < to; y++ {
				out := b.data[y*lw : (y+1)*lw]
				clear(out)
				for sy := y * step; sy < min((y+1)*step, h); sy++ {
					row := src[sy*w : (sy+1)*w]
					for x := range out {
						var sum float32
						for _, v := range row[x*step : min((x+1)*step, w)] {
							sum += v
						}
						out[x] += sum * share
					}
				}
			}
		})
	}
	// The lower resolution and [blurred.row] blur a little too.
	v := sigma * sigma
	if step > 1 {
		s := float32(step * step)
		v = (v - (s-1)/12 - s/6) / s
	}
	tmp := r.floats(lw * lh)
	blurWith(parallel, b.data, tmp, lw, lh, float32(math.Sqrt(float64(v))))
	r.free(tmp)
}

// row writes the blur at x, x+1 and so on, y, in pixels of the source.
func (b *blurred) row(out []float32, x, y float32) {
	u, v := (x-b.shift)/b.step, (y-b.shift)/b.step
	iy := floor(v)
	fy := v - float32(iy)
	var none []float32
	line := func(y int) []float32 {
		if y < 0 || y >= b.h {
			return none
		}
		return b.data[y*b.w : (y+1)*b.w]
	}
	above, below := line(iy), line(iy+1)
	if above == nil && below == nil {
		clear(out)
		return
	}
	if above == nil {
		above, below, fy = below, nil, 1-fy
	}
	at := func(i int) float32 {
		if i < 0 || i >= b.w {
			return 0
		}
		a := above[i] * (1 - fy)
		if below != nil {
			a += below[i] * fy
		}
		return a
	}
	step := 1 / b.step
	i := floor(u)
	left, right := at(i), at(i+1)
	f := u - float32(i)
	for x := range out {
		out[x] = left + (right-left)*f
		f += step
		for f >= 1 {
			f--
			i++
			left, right = right, at(i+1)
		}
	}
}
