package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestApertureGuides(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const w, h = 80, 40
	s := causticStage(t, w, h, Config{HardwareRayQueries: true})
	s.looksDown(1)
	s.p.Sun = gfx.DirectionalLight{}
	env := bakedSky(16, 0)
	for _, face := range env.Specular[0] {
		for i := 0; i < len(face); i += 8 {
			for k := range 3 {
				ibl.PutF16(face[i+2*k:], 1)
			}
		}
	}
	s.p.Environment.IBL = env
	s.p.Environment.Intensity = 1
	s.p.Views[0].Lens.FStop = .55
	s.p.Views[0].Lens.FocusDistance = .22
	// Inverse depth changes across the aperture long before a pinhole ID
	// changes. A blue reflector behind the fence forms an isolated disc.
	s.put(shapes.QuadMesh(), matte(0), mgl32.Vec3{}, mgl32.Vec3{4, 1, 4})
	red := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, 1}, Metallic: 1}
	for _, x := range []float32{-.078, -.039, 0} {
		s.put(shapes.QuadMesh(), red, mgl32.Vec3{x, .88, 0}, mgl32.Vec3{.003, 1, .15})
	}
	blue := red
	blue.BaseColor = mgl32.Vec4{0, 0, 1, 1}
	s.put(shapes.QuadMesh(), blue, mgl32.Vec3{.4, .05, 0}, mgl32.Vec3{.025, 1, .025})
	c := ReferenceSettings{Samples: 512, ThinLens: true, Bounces: 2, Seed: 19, Sobol: true, ResetHistory: true}
	dense := captureCaustics(t, s, c)
	c.Samples = 32
	c.Seed = 37
	c.DenoisePasses = 1
	plain := captureCaustics(t, s, c)
	c.ApertureGuides = true
	guided := captureCaustics(t, s, c)
	var leak [2]float64
	var mass, inertia [3]float64
	var changed int
	for i, p := range dense.Pixels {
		if plain.Pixels[i] != guided.Pixels[i] {
			t.Fatal("raw radiance changed", i)
		}
		if plain.Denoised[i] != guided.Denoised[i] {
			changed++
		}
		for j, v := range []mgl32.Vec3{plain.Denoised[i], guided.Denoised[i], p.Beauty()} {
			if i%w < 50 {
				if j < 2 && p.Beauty()[0] < .002 {
					leak[j] += float64(v[0])
				}
			} else {
				x, y := float64(i%w)+.5-60, float64(i/w)+.5-20
				mass[j] += float64(v[2])
				inertia[j] += float64(v[2]) * (x*x + y*y)
			}
		}
	}
	var diameter [3]float64
	for j := range diameter {
		diameter[j] = math.Sqrt(8 * inertia[j] / mass[j])
	}
	t.Logf("changed %d, foreground leakage %v, disc equivalent diameters plain, guided, reference %v", changed, leak, diameter)
	if !(changed > 0 && leak[1] < leak[0] && math.Abs(diameter[1]-diameter[2]) < 1.5) {
		t.Fatal("defocused edges")
	}
}
