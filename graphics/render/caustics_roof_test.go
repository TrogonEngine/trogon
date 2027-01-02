package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestReferenceCausticRoof(t *testing.T) {
	s := causticStage(t, 128, 128, Config{HardwareRayQueries: true})
	s.looksDown(30)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Angle: -1, Shadows: true}
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.2, 0}, mgl32.Vec3{32, .2, 32})
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 117, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 1 << 18, Radius: .55}}
	var flux, seam [2]float64
	for i := range 2 {
		s.p.Instances = s.p.Instances[:1]
		// The camera is under the roof. Both launch regions are above
		// the frustum, while their projected light fills its centre.
		for panel := range i + 1 {
			s.put(shapes.CubeMesh(), glass, mgl32.Vec3{float32(panel*2-i) * 12, 36, 0}, mgl32.Vec3{24 / float32(i+1), .025, 8})
		}
		img := captureCaustics(t, s, c)
		patches := s.r.caustics.casters
		if len(patches) != 2 || (patches[0].slot == patches[1].slot) != (i == 0) {
			t.Fatalf("expected two regions across %d roof panels: %+v", i+1, patches)
		}
		for j, p := range img.Pixels {
			x, z := j%128-64, j/128-64
			if z < -32 || z >= 32 {
				continue
			}
			flux[i] += float64(p.Indirect[1]) / 8192
			if x >= -2 && x < 2 {
				seam[i] += float64(p.Indirect[1]) / 256
			}
		}
		t.Logf("%d roof panels: mean %.5f seam %.5f ratio %.5f", i+1, flux[i], seam[i], seam[i]/flux[i])
		if !(math.Abs(flux[i]*math.Pi/.8-1) < .05 && math.Abs(seam[i]/flux[i]-1) < .07) {
			t.Error("missing or doubled roof illumination")
		}
	}
	if math.Abs(flux[0]/flux[1]-1) > .025 || math.Abs(seam[0]/seam[1]-1) > .05 {
		t.Fatal("patch ownership changed the beam")
	}
}
