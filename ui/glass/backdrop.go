package glass

import (
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// parallel calls do for each row, from several goroutines.
func parallel(from, to int, do func(y int)) {
	workers := min(runtime.GOMAXPROCS(0), (to-from+7)/8)
	if workers <= 1 {
		for y := from; y < to; y++ {
			do(y)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				end := from + int(next.Add(8))
				if end-8 >= to {
					return
				}
				for y := end - 8; y < min(end, to); y++ {
					do(y)
				}
			}
		})
	}
	wg.Wait()
}

// Light adds up only in linear values, so that a lamp stays bright when it is
// blurred. These are tables, as each pixel needs several.
var (
	toLinear [256]float32
	toGamma  [4097]float32
	fromUnit [1025]float32
)

func init() {
	linear := func(v float64) float64 {
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	for i := range toLinear {
		toLinear[i] = float32(linear(float64(i) / 255))
	}
	for i := range fromUnit {
		fromUnit[i] = float32(linear(float64(i) / 1024))
	}
	for i := range toGamma {
		// The square root spreads the dark values, which need more places.
		v := float64(i) / 4096
		v *= v
		if v <= .0031308 {
			toGamma[i] = float32(v * 12.92)
		} else {
			toGamma[i] = float32(1.055*math.Pow(v, 1/2.4) - .055)
		}
	}
}

func encode(v float32) float32 {
	if !(v > 0) {
		return 0
	}
	return toGamma[int(min(float32(math.Sqrt(float64(v))), 1)*4096+.5)]
}

func decode(v float32) float32 {
	v = min(max(v, 0), 1) * 1024
	i := int(v)
	if i == 1024 {
		return fromUnit[1024]
	}
	part := v - float32(i)
	return fromUnit[i]*(1-part) + fromUnit[i+1]*part
}

// backdrop is a blurred copy of what is behind a pane, in linear light. A
// wide blur has fewer pixels, as nobody can see them.
type backdrop struct {
	pix    []float32 // three for each pixel
	w, h   int
	x0, y0 float32 // of its first pixel in the picture
	step   float32 // pixels of the picture for one of these
}

// buffers are those of earlier panes, as a game draws some in every frame.
var buffers sync.Pool

// buffer returns numbers that are not zero.
func buffer(n int) []float32 {
	if b, ok := buffers.Get().(*[]float32); ok && cap(*b) >= n {
		return (*b)[:n]
	}
	return make([]float32, n)
}

func (b *backdrop) free() { buffers.Put(&b.pix) }

// newBackdrop copies the area and as much around it as the glass can show.
func newBackdrop(img *image.RGBA, area image.Rectangle, sigma float32, far int) *backdrop {
	step := max(1, int(sigma/2.5))
	far += int(3*sigma) + 2*step
	r := area.Inset(-far).Intersect(img.Rect)
	if r.Empty() { // the glass is beside the picture, or only its shadow shows
		return &backdrop{pix: make([]float32, 3), w: 1, h: 1, step: 1}
	}
	b := &backdrop{w: (r.Dx() + step - 1) / step, h: (r.Dy() + step - 1) / step, x0: float32(r.Min.X), y0: float32(r.Min.Y), step: float32(step)}
	b.pix = buffer(3 * b.w * b.h)
	parallel(0, b.h, func(y int) {
		out := b.pix[3*y*b.w : 3*(y+1)*b.w]
		for x := range b.w {
			var sum [3]float32
			n := float32(0)
			for sy := r.Min.Y + y*step; sy < min(r.Min.Y+(y+1)*step, r.Max.Y); sy++ {
				from := r.Min.X + x*step
				row := img.Pix[img.PixOffset(from, sy):]
				for i := range min(step, r.Max.X-from) {
					sum[0] += toLinear[row[4*i]]
					sum[1] += toLinear[row[4*i+1]]
					sum[2] += toLinear[row[4*i+2]]
					n++
				}
			}
			out[3*x], out[3*x+1], out[3*x+2] = sum[0]/n, sum[1]/n, sum[2]/n
		}
	})
	b.blur(sigma / float32(step))
	return b
}

func (b *backdrop) blur(sigma float32) {
	if sigma < .3 {
		return
	}
	n := int(math.Ceil(float64(3 * sigma)))
	kernel := make([]float32, n+1)
	sum := float32(0)
	for i := range kernel {
		kernel[i] = float32(math.Exp(-float64(i*i) / float64(2*sigma*sigma)))
		sum += kernel[i]
		if i > 0 {
			sum += kernel[i]
		}
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	tmp := buffer(len(b.pix))
	defer buffers.Put(&tmp)
	parallel(0, b.h, func(y int) {
		in, out := b.pix[3*y*b.w:3*(y+1)*b.w], tmp[3*y*b.w:3*(y+1)*b.w]
		for x := range b.w {
			for c := range 3 {
				v := in[3*x+c] * kernel[0]
				for i := 1; i <= n; i++ {
					v += kernel[i] * (in[3*max(x-i, 0)+c] + in[3*min(x+i, b.w-1)+c])
				}
				out[3*x+c] = v
			}
		}
	})
	parallel(0, b.h, func(y int) {
		out := b.pix[3*y*b.w : 3*(y+1)*b.w]
		row := func(y int) []float32 { return tmp[3*y*b.w : 3*(y+1)*b.w] }
		for i, v := range row(y) {
			out[i] = v * kernel[0]
		}
		for i := 1; i <= n; i++ {
			up, down, k := row(max(y-i, 0)), row(min(y+i, b.h-1)), kernel[i]
			for j := range out {
				out[j] += k * (up[j] + down[j])
			}
		}
	})
}

// place returns the four pixels around a place and their weights.
func (b *backdrop) place(x, y float32) (i, right, down int, fx, fy float32) {
	x = min(max((x-b.x0)/b.step-.5, 0), float32(b.w-1))
	y = min(max((y-b.y0)/b.step-.5, 0), float32(b.h-1))
	ix, iy := int(x), int(y)
	if ix+1 < b.w {
		right = 3
	}
	if iy+1 < b.h {
		down = 3 * b.w
	}
	return 3 * (iy*b.w + ix), right, down, x - float32(ix), y - float32(iy)
}

func (b *backdrop) channel(x, y float32, c int) float32 {
	i, right, down, fx, fy := b.place(x, y)
	i += c
	top := b.pix[i]*(1-fx) + b.pix[i+right]*fx
	low := b.pix[i+down]*(1-fx) + b.pix[i+down+right]*fx
	return top*(1-fy) + low*fy
}

func (b *backdrop) color(x, y float32) (c [3]float32) {
	i, right, down, fx, fy := b.place(x, y)
	for k := range c {
		top := b.pix[i+k]*(1-fx) + b.pix[i+k+right]*fx
		low := b.pix[i+k+down]*(1-fx) + b.pix[i+k+down+right]*fx
		c[k] = top*(1-fy) + low*fy
	}
	return c
}
