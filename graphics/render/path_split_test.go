package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// splitStage looks through glass into a room that small lamps light.
func splitStage(t *testing.T, rough, half float32, solid bool) *stage {
	s := newIndirectStage(t, 160, 120, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	indirectRoom(s)
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: rough, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: solid}}
	s.put(shapes.CubeMesh(), glass, mgl32.Vec3{0, 0, -2}, mgl32.Vec3{2, 2, max(half, .02)})
	if half == 0 {
		in := &s.p.Instances[len(s.p.Instances)-1]
		in.Mesh = s.mesh(shapes.QuadMesh())
		in.Transform = mgl32.Translate3D(0, 0, -2).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)).Mul4(mgl32.Scale3D(2, 1, 2))
	}
	return s
}

// afterCut is the picture that frames frames after a cut leave.
func (s *stage) afterCut(l gfx.LightTracing, frames int) []mgl32.Vec3 {
	l.Mode, l.Bounces = gfx.TracedFull, 5
	s.p.Environment.LightTracing = l
	s.traced(gfx.TracedFull, 1)
	s.p.Views[0].Lens.Cut = true
	px := s.settle(1)
	s.p.Views[0].Lens.Cut = false
	if frames > 1 {
		px = s.settle(frames - 1)
	}
	return px
}

// paneError is the RMS error of what shows in the glass, relative to it.
func paneError(got, want []mgl32.Vec3) float64 {
	var gap, sum float64
	for y := 20; y < 100; y++ {
		for x := 30; x < 130; x++ {
			g, w := float64(luminance(got[y*160+x])), float64(luminance(want[y*160+x]))
			gap, sum = gap+(g-w)*(g-w), sum+w
		}
	}
	return math.Sqrt(gap*80*100) / sum
}

// A still picture settles whatever way the paths take through the glass.
func TestSplitGlassSettles(t *testing.T) {
	for _, c := range []struct {
		name        string
		rough, half float32
		solid       bool
	}{{"thin sheet", .045, 0, false}, {"rough sheet", .3, 0, false}, {"slab", .045, .02, true}, {"rough box", .3, .02, false}} {
		s := splitStage(t, c.rough, c.half, c.solid)
		want := beauty(t, s, ReferenceSettings{Samples: 512, Bounces: 8, Seed: 5})
		whole := paneError(s.afterCut(gfx.LightTracing{NoFilter: true, History: 400}, 150), want)
		split := paneError(s.afterCut(gfx.LightTracing{NoFilter: true, History: 400, SplitGlass: true}, 150), want)
		t.Logf("%s: error %.4f, with separate histories %.4f", c.name, whole, split)
		if split > 1.15*whole {
			t.Errorf("%s never settles", c.name)
		}
	}
}

// What leaves the view behind still glass does not stay in its history.
func TestSplitGlassForgets(t *testing.T) {
	for _, rough := range []float32{.045, .3} {
		s := splitStage(t, rough, .02, false)
		s.p.Lights, s.p.Instances = nil, s.p.Instances[len(s.p.Instances)-1:]
		glow := matte(0)
		glow.Emissive = mgl32.Vec3{4, 4, 4}
		s.put(shapes.CubeMesh(), glow, mgl32.Vec3{0, 0, -4}, mgl32.Vec3{.6, .6, .1})
		mean := func(px []mgl32.Vec3) (sum float32) {
			for y := 50; y < 70; y++ {
				for x := 70; x < 90; x++ {
					sum += luminance(px[y*160+x]) / 400
				}
			}
			return sum
		}
		on := mean(s.afterCut(gfx.LightTracing{NoFilter: true, SplitGlass: true}, 60))
		s.p.Instances[len(s.p.Instances)-1].Transform[12] = 100
		off := mean(s.settle(1))
		t.Logf("roughness %v: lit %.3f, one frame after the light left %.3f, later %.3f %.3f %.3f", rough, on, off, mean(s.settle(1)), mean(s.settle(1)), mean(s.settle(60)))
		if on < 1 || off > .05*on {
			t.Error("the light lingers")
		}
	}
}

// Neither the filter nor the network leaves fresh pixels as they are.
func TestSplitGlassFilter(t *testing.T) {
	s := splitStage(t, .045, 0, false)
	want := beauty(t, s, ReferenceSettings{Samples: 512, Bounces: 8, Seed: 5})
	for _, frames := range []int{1, 4, 16} {
		raw := paneError(s.afterCut(gfx.LightTracing{SplitGlass: true, NoFilter: true}, frames), want)
		filter := paneError(s.afterCut(gfx.LightTracing{SplitGlass: true}, frames), want)
		network := paneError(s.afterCut(gfx.LightTracing{SplitGlass: true, Neural: true}, frames), want)
		t.Logf("%d frames: error %.4f, filtered %.4f, with the network %.4f", frames, raw, filter, network)
		if filter > .55*raw || network > .6*raw {
			t.Error("the light through glass stays noisy")
		}
	}
}
