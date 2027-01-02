package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Parallel rays keep the slices as wide as the view at every distance.
func TestOrthographicSlices(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	const half = 10
	proj, err := assets.ModelCamera{Kind: assets.ModelCameraOrthographic, XMag: half, YMag: half, Near: .1, Far: 100}.Projection(1)
	if err != nil {
		t.Fatal(err)
	}
	p := &gfx.FramePacket{Sun: gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Shadows: true}}
	for _, shift := range []float32{0, 5} {
		pr := mgl32.Translate3D(shift/half, 0, 0).Mul4(proj) // off its axis
		v := &gfx.View{Width: 64, Height: 64, View: mgl32.Ident4(), Proj: pr}
		var targets viewTargets
		r.fitCascades(p, v, &targets)
		start := float32(.1)
		for c, s := range targets.slices[:r.cascades()] {
			end := r.frame.CascadeSplits[c]
			// The bounding sphere of a box as wide as the view, with room for
			// the overlap of the cascades and rounding.
			if most := (mgl32.Vec3{half, half, end / 2}).Len() + .1; s[3] > most {
				t.Errorf("shift %v cascade %d: radius %v, want at most %v", shift, c, s[3], most)
			}
			for _, d := range []float32{start, end} {
				for _, x := range []float32{-half, half} {
					for _, y := range []float32{-half, half} {
						at := mgl32.Vec3{x - shift, y, -d}
						if gap := at.Sub(s.Vec3()).Len() - s[3]; gap > 1e-3 {
							t.Errorf("shift %v cascade %d: corner %v is %v m outside", shift, c, at, gap)
						}
					}
				}
			}
			start = end
		}
	}
}

func TestOrthographicSunShadow(t *testing.T) {
	s := newIndirectStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true, ShadowSize: 1024})
	p := s.p
	p.Environment.Intensity = .00001
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 20, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	p.Views[0].Proj = orthoReverseZ(5, 5, .1, 100)
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{20, .1, 20})
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{-2, 2, 0}, mgl32.Vec3{.25, .25, .25})
	px := s.settle(3)
	shadow, lit := around(px, s.floorPixel(0, 0), 128, 1)[0], around(px, s.floorPixel(0, 3), 128, 1)[0]
	if lit < .1 || shadow > .05*lit {
		t.Errorf("shadow %.3f on a floor of %.3f", shadow, lit)
	}
}
