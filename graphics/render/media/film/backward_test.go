package film

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestBackwardReveal(t *testing.T) {
	const w, h = 20, 8
	wall := func(shift int, cut bool) *render.ReferenceFrame {
		f := &render.ReferenceFrame{Width: w, Height: h, Pixels: make([]render.ReferencePixel, w*h)}
		for i := range f.Pixels {
			p := render.ReferencePixel{Normal: mgl32.Vec3{0, 0, 1}, Roughness: .8, Depth: 3, PreviousDepth: 3, Object: 1, Motion: mgl32.Vec2{1, 0}, Direct: mgl32.Vec3{1, 0, 0}}
			p.Indirect[1] = float32((i+i/w)%2) * 2
			if i%w < 10-3*shift {
				p.Depth = 1
				p.Object = 2
				p.Indirect[1] = 8
			}
			if cut {
				p.PreviousDepth = 0
				p.Indirect[1] = 90
			}
			f.Pixels[i] = p
		}
		return f
	}
	var hst exposureHistory
	hst.backward = true
	expose := func(f *render.ReferenceFrame) {
		hst.begin(w, h)
		hst.accumulate(f, scanBand{rows: h}, 1)
	}
	expose(wall(0, false))
	reveal := wall(1, false)
	raw := slices.Clone(reveal.Pixels)
	expose(reveal)
	before := slices.Clone(reveal.Denoised)
	next := wall(2, false)
	expose(next)
	hst.refine(reveal)
	var prior, after float32
	for y := range h {
		for x := 7; x < 9; x++ {
			i := y*w + x
			a, b := before[i][1]-1, reveal.Denoised[i][1]-1
			prior += a * a
			after += b * b
		}
	}
	if !(prior > 0 && after < prior*.1) || !slices.Equal(raw, reveal.Pixels) {
		t.Fatal("reveal", prior, after)
	}
	t.Logf("first visible wall squared error %g to %g", prior, after)
	saved := slices.Clone(next.Denoised)
	expose(wall(3, true))
	hst.refine(next)
	if !slices.Equal(saved, next.Denoised) {
		t.Fatal("cut leaked backward")
	}
}
