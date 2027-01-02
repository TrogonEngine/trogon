package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestProgressiveGather(t *testing.T) {
	s := referenceCausticStage(t)
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(shapes.SphereMesh(36, 72), glass, mgl32.Vec3{1.4, .95, 0}, mgl32.Vec3{.8, .8, .8})
	c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 187, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 1 << 18, Radius: .04}}
	ref := captureCaustics(t, s, c)
	c.Caustics.Photons = 4096
	c.Caustics.Radius = .16
	for _, n := range []int{1, 4, 16, 64} {
		c.DenoisePasses = n
		if n == 1 {
			c.DenoisePasses = 0
		}
		var power, width, err [2]float64
		for k := range 2 {
			c.Caustics.Progressive = k == 1
			f := captureCaustics(t, s, c)
			var squares float64
			for i, p := range f.Pixels {
				light := float64(p.Indirect[1])
				power[k] += light
				squares += light * light
				d := light - float64(ref.Pixels[i].Indirect[1])
				err[k] += d * d
			}
			width[k] = 2 * power[k] / math.Sqrt(math.Pi*squares)
		}
		t.Logf("%d passes, final radius %.4f, total flux %v, equivalent diameter %v, squared error %v", n, c.Caustics.forPass(n-1).radius(), power, width, err)
		if !(power[0] > 0 && math.Abs(power[1]/power[0]-1) < .04) || n == 1 && err[0] != err[1] || n == 64 && !(err[1] < err[0] && width[1] < width[0]) {
			t.Error("progressive focus", n)
		}
	}
}
