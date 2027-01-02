package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"os"
	"strings"
	"testing"
)

func flattenDeep(stack []DeepSample, depth float32, card mgl32.Vec3) mgl32.Vec3 {
	color := mgl32.Vec3{}
	weight := float32(1)
	for _, s := range stack {
		if s.Z > depth {
			break
		}
		color = color.Add(s.Color.Mul(weight))
		weight *= 1 - s.Alpha
	}
	return color.Add(card.Mul(weight))
}

func TestDeepExposure(t *testing.T) {
	a := []DeepSample{{1, 3, .75, mgl32.Vec3{.75, 0, 0}}}
	b := []DeepSample{{2, 2, 1, mgl32.Vec3{0, 0, 1}}}
	c := BlendDeep(a, b, .25)
	if len(c) != 3 || c[0].ZBack != 2 || c[1].Z != 2 || c[2].Z != 2 || math.Abs(float64(c[0].Alpha)-.375) > 1e-6 || flattenDeep(c, 4, mgl32.Vec3{}).Sub(mgl32.Vec3{.5625, 0, .25}).Len() > 1e-6 {
		t.Fatal(c)
	}
}

func TestDeepSmoke(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := causticStage(t, 16, 16, Config{HardwareRayQueries: true})
	s.p.Sun = gfx.DirectionalLight{}
	s.looksDown(5)
	panel := matte(0)
	panel.Emissive = mgl32.Vec3{.1, .2, 2}
	size := mgl32.Vec3{6, 1, 6}
	s.put(shapes.QuadMesh(), panel, mgl32.Vec3{}, size)
	id := s.volume(block(t, 2, gfx.VolumePoint{Density: 1, Emission: 1}))
	for i, y := range []float32{3.75, 1.25} {
		var color mgl32.Vec3
		color[i] = 1
		s.p.Volumes = append(s.p.Volumes, gfx.Volume{Volume: id, Transform: mgl32.Translate3D(0, y, 0).Mul4(mgl32.Scale3D(4, .4, 4)), Density: .65, Albedo: mgl32.Vec3{1e-7, 1e-7, 1e-7}, Emission: color})
	}
	c := ReferenceSettings{Samples: 4, Bounces: 1, DeepSamples: 12, Centred: true, SeparatePasses: true, Mattes: true, ResetHistory: true}
	f := captureCaustics(t, s, c)
	c.DeepSamples = 4
	if _, err := s.r.TraceReference(t.Context(), s.p, c); err == nil || !strings.Contains(err.Error(), "deep records") {
		t.Fatal("capacity", err)
	}
	panel.Emissive = mgl32.Vec3{.8, .4, .1}
	s.put(shapes.QuadMesh(), panel, mgl32.Vec3{0, 2.5, 0}, size)
	c.DeepSamples = 0
	direct := captureCaustics(t, s, c)
	var flat, card float32
	for i, stack := range f.Deep {
		if len(stack) != 3 || stack[0].ZBack >= 2.5 || stack[1].Z <= 2.5 || stack[0].Alpha < .2 || stack[1].Alpha < .2 || stack[0].Color[0] < .1 || stack[1].Color[1] < .1 {
			t.Fatalf("pixel %d %+v", i, stack)
		}
		flat = max(flat, flattenDeep(stack, 1e4, mgl32.Vec3{}).Sub(f.Pixels[i].Beauty()).Len())
		card = max(card, flattenDeep(stack, 2.5, panel.Emissive).Sub(direct.Pixels[i].Beauty()).Len())
	}
	t.Logf("max error flat %g, card %g, centre %+v", flat, card, f.Deep[136])
	if !(flat < 2e-5 && card < 2e-5) {
		t.Fatal("deep composite mismatch")
	}
}

func TestDeepTransparency(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := causticStage(t, 8, 8, Config{HardwareRayQueries: true})
	s.p.Sun = gfx.DirectionalLight{}
	s.looksDown(4)
	panel := matte(0)
	panel.Emissive = mgl32.Vec3{0, 0, 1}
	size := mgl32.Vec3{5, 1, 5}
	s.put(shapes.QuadMesh(), panel, mgl32.Vec3{}, size)
	c := ReferenceSettings{Samples: 64, Bounces: 3, DeepSamples: 64, Centred: true, Seed: 11, ResetHistory: true}
	for _, glass := range []bool{false, true} {
		p := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, .5}, Roughness: 1, Emissive: mgl32.Vec3{1, 0, 0}}
		if glass {
			p = gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5}
		}
		id, err := s.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: p})
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances = append(s.p.Instances[:1], gfx.Instance{Mesh: s.p.Instances[0].Mesh, Material: id, Transform: mgl32.Translate3D(0, 2, 0).Mul4(mgl32.Scale3D(5, 1, 5)), Color: mgl32.Vec4{1, 1, 1, 1}})
		f := captureCaustics(t, s, c)
		var alpha float32
		for i, stack := range f.Deep {
			if len(stack) < 2 || stack[0].Z > 2.01 || stack[len(stack)-1].Z < 3.99 || flattenDeep(stack, 1e4, mgl32.Vec3{}).Sub(f.Pixels[i].Beauty()).Len() > 1e-5 {
				t.Fatalf("glass %v pixel %d %+v", glass, i, stack)
			}
			for _, p := range stack {
				if p.Z < 3 {
					alpha += p.Alpha / float32(len(f.Deep))
				}
			}
		}
		t.Logf("glass %v mean coverage %.4f", glass, alpha)
		if glass && !(alpha > .06 && alpha < .10) || !glass && !(alpha > .45 && alpha < .55) {
			t.Fatal(alpha)
		}
	}
}

// The glow of a pane stays in front of what is put behind it.
func TestDeepGlassGlow(t *testing.T) {
	s, look := paneStage(t)
	pane := clearPane(1.5, gfx.MaterialOptics{})
	pane.Emissive = mgl32.Vec3{1, 0, 0}
	look(pane, true)
	c := ReferenceSettings{Samples: 64, Bounces: 2, DeepSamples: 128, Seed: 5, Centred: true, ResetHistory: true}
	f := captureCaustics(t, s, c)
	card := matte(0)
	card.Emissive = mgl32.Vec3{0, .5, 0}
	s.put(shapes.CubeMesh(), card, mgl32.Vec3{0, 0, -3}, mgl32.Vec3{20, 20, .01})
	c.DeepSamples = 0
	direct := captureCaustics(t, s, c)
	var flat, composite float32
	for i, stack := range f.Deep {
		flat = max(flat, flattenDeep(stack, 1e4, mgl32.Vec3{}).Sub(f.Pixels[i].Beauty()).Len())
		composite = max(composite, flattenDeep(stack, 2.99, card.Emissive).Sub(direct.Pixels[i].Beauty()).Len())
	}
	t.Logf("max error flat %g, with a card %g, centre %+v", flat, composite, f.Deep[136])
	// The capture with the card splits the samples at the glass by quota.
	if !(flat < 1e-4 && composite < .02) {
		t.Error("the glow is not at the pane")
	}
}
