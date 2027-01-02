package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"testing"
)

// The floor blocks three strong lights below the prism. Their rays aim
// away from every visible receiver. Only the overhead beam reaches it.
func TestReferenceCausticBudget(t *testing.T) {
	s := referenceCausticStage(t)
	s.p.Sun = gfx.DirectionalLight{}
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.4, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(shapes.PrismMesh(), glass, mgl32.Vec3{.6, 1.4, 0}, mgl32.Vec3{.35, .35, .35})
	prism := &s.p.Instances[1]
	prism.Transform = prism.Transform.Mul4(mgl32.HomogRotate3DX(-math.Pi / 2))
	l := gfx.Light{Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{2.4, 4, 0}, Range: 14, Intensity: 24, Radius: .001, Shadows: true}
	s.p.Lights = []gfx.Light{l}
	for i := range 3 {
		l.Position = mgl32.Vec3{.6, -2, float32(i - 1)}
		l.Intensity = 96
		s.p.Lights = append(s.p.Lights, l)
	}
	c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 37, ResetHistory: true, Scene: true, Caustics: ReferenceCaustics{Photons: 1 << 17, Radius: .07}}
	// The dense control spends every launch on the unobstructed source.
	lamps := s.p.Lights
	s.p.Lights = lamps[:1]
	dense := captureCaustics(t, s, c)
	s.p.Lights = lamps
	for _, budget := range []uint32{2048, 8192} {
		c.Caustics.Photons = budget
		var energy, ref, norm, err float64
		for _, seed := range []uint32{17, 39, 71, 103, 241} {
			c.Seed = seed
			img := captureCaustics(t, s, c)
			for i, p := range img.Pixels {
				v, d := float64(p.Indirect[1]), float64(dense.Pixels[i].Indirect[1])
				energy += v
				ref += d
				err += (v - d) * (v - d)
				norm += d * d
			}
		}
		t.Logf("small prism, %d vs 131072 photons: relative RMS %.5f, flux %.5f / %.5f = %.5f", budget, math.Sqrt(err/norm), energy, ref, energy/ref)
		if !(ref > 0 && err < 1.25*norm*2048/float64(budget) && math.Abs(energy/ref-1) < .10) {
			t.Error("lost prism focus")
		}
	}
}
