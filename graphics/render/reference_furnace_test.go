package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A lossless frosted pane between two uniform hemispheres. Encode the
// reflected hemisphere in red and the transmitted one in green. Their
// sum must recover the white furnace even if the lobe weights change.
func TestReferenceGlassFurnace(t *testing.T) {
	s := causticStage(t, 9, 9, Config{HardwareRayQueries: true})
	s.p.Views[0].View = mgl32.Ident4()
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.15, 1, .01)
	s.p.Sun = gfx.DirectionalLight{}
	black := mgl32.Vec4{0, 0, 0, 1}
	for i, l := range []mgl32.Vec3{{1, 0, 0}, {0, 1, 0}} {
		s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: black, Emissive: l}, mgl32.Vec3{0, 0, float32(1 - 6*i)}, mgl32.Vec3{2000, 2000, .02})
	}
	for _, solid := range []bool{false, true} {
		s.p.Instances = s.p.Instances[:2]
		if solid {
			s.put(shapes.CubeMesh(), matte(1), mgl32.Vec3{0, 0, -2}, mgl32.Vec3{60, 60, .05})
		} else {
			s.put(shapes.QuadMesh(), matte(1), mgl32.Vec3{0, 0, -2}, mgl32.Vec3{60, 60, 60})
			q := &s.p.Instances[2]
			q.Transform = q.Transform.Mul4(mgl32.HomogRotate3DX(math.Pi / 2))
		}
		for _, rough := range []float32{0, .3, .55, .75, 1} {
			s.p.Instances[2].Material = s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Thickness: .1, Roughness: rough, Optics: gfx.MaterialOptics{SolidGlass: solid}})
			img := captureCaustics(t, s, ReferenceSettings{Samples: 256, Bounces: 12, Centred: true, Seed: 87, ResetHistory: true})
			var r, g float64
			for _, p := range img.Pixels {
				r += float64(p.Beauty()[0]) / 81
				g += float64(p.Beauty()[1]) / 81
			}
			t.Logf("solid %t roughness %.2f reflected %.5f transmitted %.5f total %.5f", solid, rough, r, g, r+g)
			if !(r > .01 && g > .1 && math.Abs(r+g-1) < .04) {
				t.Error("furnace loss", solid, rough, r+g)
			}
		}
	}
}
