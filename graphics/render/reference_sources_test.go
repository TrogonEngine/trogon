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

func TestReferenceSources(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, HardwareRayQueries: true})
	p := s.p
	w := mgl32.Vec4{1, 1, 1, 1}
	cube := s.mesh(shapes.CubeMesh())
	panel := func(x, y, z, width, height float32) gfx.Instance {
		return gfx.Instance{Mesh: cube, Color: w, Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.Scale3D(width, height, .01))}
	}
	p.Instances = []gfx.Instance{panel(0, 0, -4, 3, 3)}
	glow, err := s.r.CreateMaterial(&gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{Roughness: 1, BaseColor: w, Emissive: w.Vec3().Mul(80)}})
	if err != nil {
		t.Fatal(err)
	}
	sign := panel(0, 0, 1, .52, .52)
	sign.Mesh = s.mesh(shapes.QuadMesh())
	sign.Material = glow
	sign.Transform = mgl32.Translate3D(0, 0, 1).Mul4(mgl32.HomogRotate3DX(-math.Pi / 2)).Mul4(mgl32.Scale3D(.52, 1, .52))
	p.Instances = append(p.Instances, sign)
	compare := func(settings ReferenceSources) {
		t.Helper()
		estimate := func(choice ReferenceSources) (float64, float64) {
			var frames [2]*ReferenceFrame
			for i := range frames {
				cfg := ReferenceSettings{Sources: choice, SeparatePasses: true, Samples: 32, Bounces: 2, Seed: uint32(i*70001 + 123), Centred: true}
				f, err := s.r.TraceReference(t.Context(), p, cfg)
				if err != nil {
					t.Fatal(err)
				}
				for j, pixel := range f.Pixels {
					b := f.Passes[j]
					v := b.SecondaryMesh
					if settings.Sky {
						v = b.Environment
					}
					if pixel.Indirect.Sub(v).Len() > 1e-5 {
						t.Fatalf("source pass mismatch at %d, indirect %v passes %+v", j, pixel.Indirect, b)
					}
				}
				frames[i] = f
			}
			var mean, squared float64
			for i, a := range frames[0].Pixels {
				x, y := float64(a.Indirect[0]), float64(frames[1].Pixels[i].Indirect[0])
				mean += .5 * (x + y)
				squared += .5 * (x - y) * (x - y)
			}
			n := float64(len(frames[0].Pixels))
			return mean / n, math.Sqrt(squared / n)
		}
		before, noise := estimate(ReferenceSources{})
		after, guided := estimate(settings)
		t.Logf("native %t %+v means %.5f -> %.5f, RMS %.5f -> %.5f", s.r.HardwareRayQueriesActive(), settings, before, after, noise, guided)
		if !(before > .05 && math.Abs(after/before-1) < .09 && guided < noise*.55) {
			t.Error("incorrect energy or insufficient noise reduction")
		}
	}
	compare(ReferenceSources{Emissive: true})
	// The rest pose misses the receiver by many metres. The sample
	// positions and the complementary hit density must both follow skinning.
	mesh := shapes.QuadMesh()
	mesh.Skin = make([]gfx.Influence, len(mesh.Vertices)/mesh.Format.Floats())
	for i := range mesh.Skin {
		mesh.Skin[i].Weights[0] = 1
	}
	pal, joints := p.AddPalette(1)
	p.Instances[1].Mesh = s.mesh(mesh)
	p.Instances[1].Palette = pal
	p.Instances[1].Transform = sign.Transform.Mul4(mgl32.Translate3D(-12, 0, 0))
	joints[0] = mgl32.Translate3D(12, 0, 0)
	compare(ReferenceSources{Emissive: true})
	joints[0] = mgl32.Translate3D(12, 0, 0).Mul4(mgl32.Scale3D(.7, 1, 1.3))
	compare(ReferenceSources{Emissive: true})
	// The only bright texels are visible through a rectangular opening.
	p.Instances = p.Instances[:1]
	p.Instances = append(p.Instances, panel(-3, 0, .5, 1.5, 5), panel(3, 0, .5, 1.5, 5), panel(0, -3, .5, 1.5, 1.5), panel(0, 3, .5, 1.5, 1.5))
	env := bakedSky(16, 0)
	for f, b := range env.Specular[0] {
		clear(b)
		if f == 4 {
			for _, i := range []int{119, 120, 135, 136} {
				for j := range 3 {
					ibl.PutF16(b[8*i+2*j:], 64)
				}
			}
		}
	}
	for _, b := range env.Irradiance {
		clear(b)
	}
	p.Environment.IBL = env
	p.Environment.Intensity = 1
	compare(ReferenceSources{Sky: true})
}

func TestCausticSources(t *testing.T) {
	s := referenceCausticStage(t)
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	white := mgl32.Vec3{1, 1, 1}
	glass := gfx.MaterialParams{BaseColor: white.Vec4(1), GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(shapes.SphereMesh(40, 80), glass, mgl32.Vec3{1.4, .95, 0}, mgl32.Vec3{.8, .8, .8})
	cfg := ReferenceSettings{Bounces: 1, Samples: 1, Centred: true, Seed: 17, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 1 << 16, Radius: .08}}
	check := func(name string, enabled bool) float32 {
		t.Helper()
		frame := captureCaustics(t, s, cfg)
		var peak, total float32
		var spot mgl32.Vec3
		for _, q := range frame.Pixels {
			if q.Object != 1 {
				continue
			}
			total += q.Indirect[0]
			if q.Indirect[0] > peak {
				peak, spot = q.Indirect[0], q.Position
			}
		}
		t.Logf("native %t %s peak %.4f total %.3f at %v", s.r.HardwareRayQueriesActive(), name, peak, total, spot)
		if enabled && !(peak > .01 && total > 1 && spot.Sub(mgl32.Vec3{.13, 0, 0}).Len() < .8) || !enabled && total != 0 {
			t.Errorf("%s: unexpected focus", name)
		}
		return total
	}
	check("dark", false)
	pos := mgl32.Vec3{5.4, 3.95, 0}
	p.Lights = []gfx.Light{{Position: pos, Direction: mgl32.Vec3{-.8, -.6, 0}, Color: white, Intensity: 25, Range: 15, Type: gfx.LightRect, Width: .35, Height: .35, Shadows: true}}
	check("rectangle", true)
	p.Lights[0].Type = gfx.LightDisc
	check("disc", true)
	p.Lights[0].Type = gfx.LightTube
	p.Lights[0].Height = .08
	check("tube", true)
	p.Lights = nil
	emitter := matte(0)
	emitter.Emissive = white.Mul(200)
	s.put(shapes.QuadMesh(), emitter, pos, mgl32.Vec3{.2, 1, .2})
	cfg.Caustics.Emissive = true
	check("mesh", true)
	p.Environment.Caustics = gfx.Caustics{Photons: 16384, Emissive: true}
	s.focused(2)
	if !s.r.CausticsActive(0) {
		t.Fatal("real-time mesh emitter missing")
	}
	p.Environment.Caustics = gfx.Caustics{}
	p.Instances = p.Instances[:2]
	cfg.Caustics.Emissive = false
	sky := bakedSky(16, 0)
	for _, b := range sky.Specular[0] {
		clear(b)
	}
	for _, b := range sky.Irradiance {
		clear(b)
	}
	for _, i := range []int{23, 24, 39, 40} {
		for k := range 3 {
			ibl.PutF16(sky.Specular[0][0][8*i+2*k:], 32)
		}
	}
	p.Environment.IBL = sky
	p.Environment.Intensity = 1
	cfg.Caustics.Sky = true
	check("sky", true)
	p.Environment.Caustics = gfx.Caustics{Photons: 16384, Sky: true}
	s.focused(2)
	if !s.r.CausticsActive(0) {
		t.Fatal("real-time sky missing")
	}
}
