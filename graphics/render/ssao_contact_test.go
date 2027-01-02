package render

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

type contactReadback struct{ gfx.Device }

func (d contactReadback) CreateTexture(desc *gfx.TextureDesc) (gfx.TextureID, error) {
	x := *desc
	if strings.HasSuffix(x.Label, ".ao") {
		x.Usage |= gfx.TextureCopySrc
	}
	return d.Device.CreateTexture(&x)
}

// Look straight down at a floor with a 10 cm step on its left half. A
// grazing ray stays within the depth bias and thickness limits throughout
// the march once it crosses x=0. Its first crossing predicts the unfiltered
// green channel without relying on the shadow map or final tone mapping.
func TestVulkanContactSteps(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	const size, steps = 128, 12
	s := newStageOnDevice(t, contactReadback{dev}, size, size, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	floor := gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}
	step := floor
	step.Transform = mgl32.Translate3D(-1, .1, 0)
	p.Instances = []gfx.Instance{floor, step}
	dir := mgl32.Vec3{1, -.08, 0}.Normalize()
	p.Sun = gfx.DirectionalLight{Direction: dir, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, ShadowDistance: 3, Angle: -1}
	p.Environment.NoAO, p.Environment.NoContactShadows = false, false
	pixels := make([]byte, size*size*4)
	for _, mode := range []string{"reference", "game", "horizon"} {
		if mode == "game" {
			if err := s.r.SetPreset("Default"); err != nil {
				t.Fatal(err)
			}
		}
		p.Environment.AO.Horizon = mode == "horizon"
		p.Frame++
		s.finish()
		if err := s.r.dev.ReadTextureRegion(s.r.views[0].ao, size, size, pixels); err != nil {
			t.Fatal(err)
		}
		var seen [steps + 1]bool
		for y := 60; y < 68; y++ {
			for x := size / 2; x < size; x++ {
				distance := (float64(x) + .5 - size/2) * 2 / (size * float64(p.Views[0].Proj[0]))
				jitter := float64((x%4)*4+y%4) / 16
				crossing := distance*steps/(contactLength*float64(dir[0])) - jitter - .5
				// A projected sample on the exact edge can round to either texel.
				if math.Abs(crossing-math.Round(crossing)) < .002 {
					continue
				}
				i := min(steps, max(0, int(math.Ceil(crossing))))
				seen[i] = true
				want := i * 255 / steps
				got := int(pixels[4*(y*size+x)+1])
				if got < want || got > want+1 {
					t.Fatalf("%s at (%d,%d), step %d: got %d, want %d or %d", mode, x, y, i, got, want, want+1)
				}
			}
		}
		for i, hit := range seen {
			if !hit {
				t.Errorf("%s did not cover step %d", mode, i)
			}
		}
	}
}

// At unit depth with half a step of jitter, the first sample moves
// 1/48 metre. Choose a projection mapping this to the exact screen edge.
func TestVulkanContactBoundary(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	const size = 128
	s := newStageOnDevice(t, contactReadback{dev}, size, size, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	p := s.p
	v := &p.Views[0]
	v.View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	floor := gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}
	p.Environment.NoContactShadows = false
	p.Instances = []gfx.Instance{floor, floor}
	pixels := make([]byte, size*size*4)
	for _, dir := range []mgl32.Vec3{{1, 0, 0}, {0, 0, 1}} {
		x, y, scale := 126, 64, float32(1.125)
		if dir[2] != 0 {
			x, y, scale = 66, 124, 2.625
		}
		p.Sun = gfx.DirectionalLight{Direction: dir.Mul(-1), Color: mgl32.Vec3{1, 1, 1}, Shadows: true, ShadowDistance: 3, Angle: -1}
		for _, inside := range []bool{false, true} {
			proj := scale
			if inside {
				proj *= .95
			}
			v.Proj[0], v.Proj[5] = proj, proj
			// A step covers only the last column or row at depth 0.9.
			at := 1 + .9*(1-2.0/size)/proj
			p.Instances[1].Transform = mgl32.Translate3D(dir[0]*at, .1, dir[2]*at)
			p.Frame++
			s.finish()
			if err := dev.ReadTextureRegion(s.r.views[0].ao, size, size, pixels); err != nil {
				t.Fatal(err)
			}
			got := pixels[4*(y*size+x)+1]
			t.Logf("pixel %d %d inside=%t visibility=%d", x, y, inside, got)
			if inside && got != 0 || !inside && got != 255 {
				t.Error("unexpected contact at screen boundary")
			}
		}
	}
}
