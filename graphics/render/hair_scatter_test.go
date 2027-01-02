package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Twist three locks into a braid. Keep projected coverage and optical
// depth constant by widening the guides as their count falls.
func TestHairMultipleScattering(t *testing.T) {
	const w = 96
	s := newStage(t, w, w, Config{DisableRayTracing: true, NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	needsCompute(t, s.r)
	// Reduce the count across the braid, keeping the distribution of
	// depths in each lock. Removing depth layers changes self-occlusion.
	braid := func(nx int) gfx.MeshID {
		m := lockMesh(mgl32.Vec3{.024, .09, .017}, nx, 24, .00055*32/float32(nx))
		for i := 0; i < len(m.Vertices); i += gfx.MeshFullVertexFloats {
			p := m.Vertices[i : i+gfx.MeshFullVertexFloats]
			lock := i / (gfx.MeshFullVertexFloats * 4 * 9 * nx * 8)
			angle := float64(p[1])*44 + float64(lock)*(2*math.Pi/3)
			p[0] += .035 * float32(math.Sin(angle))
			p[2] += .018 * float32(math.Sin(2*angle))
		}
		return s.mesh(m)
	}
	coarse, dense := braid(16), braid(32)
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 0, .36}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.54, 1, .05)
	s.p.HairVolumes = []gfx.HairVolume{{Radius: .13}}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.45, .2, 1}.Normalize(), Color: mgl32.Vec3{1, 1, 1}, Shadows: true, ShadowDistance: 2}
	measure := func(color mgl32.Vec3, mesh gfx.MeshID, weight float32) mgl32.Vec3 {
		s.p.Instances = []gfx.Instance{{Mesh: mesh, Material: hairMaterial(t, s, color, weight), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4(), MotionID: 1}}
		if err := s.r.PrewarmMaterials(); err != nil {
			t.Fatal(err)
		}
		px := s.settle(2)
		var center mgl32.Vec3
		for y := 24; y < 72; y++ {
			for x := 39; x < 57; x++ {
				center = center.Add(px[y*w+x])
			}
		}
		return center.Mul(1.0 / (48 * 18))
	}
	var result [2]mgl32.Vec3
	for i, color := range []mgl32.Vec3{{.83, .55, .19}, {.065, .033, .018}} {
		reference := measure(color, dense, 1)
		guides := measure(color, coarse, 1)
		result[i] = reference
		err := guides.Sub(reference).Len() / reference.Len()
		t.Logf("pigment %v: 768 strands %v, 384 guides %v, relative error %.4f", color, reference, guides, err)
		if !(reference[0] > reference[2] && reference[2] > 0 && err < .2) {
			t.Error("braid transport differs from dense reference")
		}
	}
	if result[0][0] < 3*result[1][0] {
		t.Error("lost pigment absorption")
	}
}
