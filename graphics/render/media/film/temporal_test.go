package film

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestTemporalDenoise(t *testing.T) {
	frame := func(phase int) *render.ReferenceFrame {
		f := &render.ReferenceFrame{Width: 8, Height: 6, Pixels: make([]render.ReferencePixel, 48)}
		for i := range f.Pixels {
			f.Pixels[i] = render.ReferencePixel{Depth: 2, PreviousDepth: 2, Object: 1, Normal: mgl32.Vec3{0, 1, 0}, Roughness: .6, Direct: mgl32.Vec3{2, 0, 0}, Emission: mgl32.Vec3{0, 3, 0}, Indirect: mgl32.Vec3{0, 0, float32((i+phase)%2) * 2}}
		}
		return f
	}
	prev := temporalDenoise(frame(0), nil)
	f := frame(1)
	raw := slices.Clone(f.Pixels)
	next := temporalDenoise(f, prev)
	for i, c := range f.Denoised {
		if c != (mgl32.Vec3{2, 3, 1}) || raw[i] != f.Pixels[i] || next.pixels[i].indirect != raw[i].Indirect {
			t.Fatal("temporal noise, raw or feedback", i, c)
		}
	}
	for _, change := range []func(*render.ReferencePixel){
		func(p *render.ReferencePixel) { p.Object = 2 },
		func(p *render.ReferencePixel) { p.PreviousDepth = 0 },
		func(p *render.ReferencePixel) { p.PreviousDepth = 1 },
		func(p *render.ReferencePixel) { p.Normal = mgl32.Vec3{1, 0, 0} },
		func(p *render.ReferencePixel) { p.Albedo[0] = 1 },
		func(p *render.ReferencePixel) { p.Layers = 2 },
		func(p *render.ReferencePixel) { p.Motion[0] = -12 },
	} {
		f = frame(1)
		change(&f.Pixels[18])
		temporalDenoise(f, prev)
		if f.Denoised[18] != f.Pixels[18].Beauty() {
			t.Fatal("history leak after rejection")
		}
	}
	f = frame(0)
	f.Pixels[18].Motion[0] = 1
	f.Pixels[20].Motion[0] = .5
	temporalDenoise(f, prev)
	if f.Denoised[18][2] != 1 || f.Denoised[20][2] != .5 {
		t.Fatal("wrong reprojection", f.Denoised[18], f.Denoised[20])
	}
	f = frame(0)
	for i := range f.Pixels {
		f.Pixels[i].Indirect = mgl32.Vec3{}
	}
	temporalDenoise(f, prev)
	for _, c := range f.Denoised {
		if c[2] != 0 {
			t.Fatal("stale light", c)
		}
	}
}

// Sweep a bright, noisy spoke across a static receiver. The exact exposure
// is the analytic fractional coverage times the spoke's mean radiance.
// A first-sample guide would reuse the bright interior at its trailing edge.
func TestShutterHistory(t *testing.T) {
	const w, h = 20, 4
	const samples = 4
	var history exposureHistory
	frame := func(shift, phase int) *render.ReferenceFrame {
		f := &render.ReferenceFrame{Width: w, Height: h, Pixels: make([]render.ReferencePixel, w*h)}
		for i := range f.Pixels {
			x := i % w
			p := render.ReferencePixel{Depth: 3, PreviousDepth: 3, Object: 1, Normal: mgl32.Vec3{0, 1, 0}, Roughness: .8}
			if x >= shift && x < shift+6 {
				p.Object, p.Depth, p.PreviousDepth = 2, 1, 1
				p.Motion[0] = -3
				p.Indirect[0] = float32(2 * ((i/w + phase) % 2))
			}
			f.Pixels[i] = p
		}
		return f
	}
	var raw, filtered, truth [w * h]float32
	for n := range 2 {
		history.begin(w, h)
		for j := range samples {
			f := frame(2+j+3*n, n)
			history.accumulate(f, scanBand{rows: h}, 1./samples)
			if n == 1 {
				for i, p := range f.Pixels {
					raw[i] += p.Indirect[0] / samples
					filtered[i] += f.Denoised[i][0] / samples
					if p.Object == 2 {
						truth[i] += 1. / samples
					}
				}
			}
		}
	}
	var before, after float32
	for i, v := range truth {
		before += (raw[i] - v) * (raw[i] - v)
		after += (filtered[i] - v) * (filtered[i] - v)
		if v == 0 && filtered[i] != 0 {
			t.Fatal("double edge outside swept spoke", i)
		}
	}
	t.Log("spoke squared error before and after", before, after)
	if !(after < .65*before && history.current.pixels[6].visibility == 0) {
		t.Fatal("history leaked across partial exposure")
	}
}

func TestFocusAndAperture(t *testing.T) {
	s, p := scene()
	s.Tracks = append([]Track{
		{Kind: Focus, Keys: []Key{{1, mgl32.Vec4{1}, false}, {3, mgl32.Vec4{9}, false}}},
		{Kind: Aperture, Keys: []Key{{0, mgl32.Vec4{2}, false}, {3, mgl32.Vec4{8}, false}, {4, mgl32.Vec4{2.8}, true}}},
	}, s.Tracks...)
	for _, check := range []struct {
		at          float64
		focus, stop float32
		cut         bool
	}{{0, 4, 2, false}, {1, 1, 4, false}, {1.5, 3, 5, false}, {3.5, 9, 8, false}, {4, 9, 2.8, true}} {
		q, _, err := s.Sample(p, check.at)
		if err != nil {
			t.Fatal(err)
		}
		v := q.Views[0]
		if v.Lens.FocusDistance != check.focus || v.Lens.FStop != check.stop || v.Lens.Cut != check.cut || mgl32.Abs(v.Optics.Gain*check.stop*check.stop-7.84) > .0001 {
			t.Fatal(check, v.Lens, v.Optics.Gain)
		}
		if check.at < 2 && v.View != mgl32.Ident4() {
			t.Fatal("focus moved camera")
		}
	}
	for _, kind := range []Kind{Focus, Aperture} {
		bad := s
		bad.Tracks = []Track{{Kind: kind, Keys: []Key{{Frame: 2}}}}
		if _, _, err := bad.Sample(p, 0); err == nil {
			t.Fatal("accepted invalid key", kind)
		}
	}
}
