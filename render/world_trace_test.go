package render

import (
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

func TestWorldMask(t *testing.T) {
	uv := make([]byte, 24)
	putFloats(uv, []float32{0, 0, 1, 0, 0, 1})
	if got := worldMask(rayAlpha{2, 1, []byte{0, 255}}, uv, 0, .5, 1); got != 0xf0f0f0f0f0f0f0f0 {
		t.Fatalf("mask %016x", got)
	}
	if worldMask(rayAlpha{}, nil, 0, .5, .25) != 0 {
		t.Fatal("cutoff")
	}
}
func TestVulkanGlassShadows(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 96, 96, Config{VirtualShadows: true, TransparentShadows: true, AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	s.looksDown(5)
	p := s.p
	p.Environment.Intensity = .00001
	p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{0, 8, 0}, Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 80, Range: 16, Shadows: true, Radius: -1}}
	q := s.mesh(testscene.QuadMesh())
	white := mgl32.Vec4{1, 1, 1, 1}
	floor := gfx.Instance{Mesh: q, Transform: mgl32.Scale3D(4, 1, 4), Color: white}
	pane := func(y float32, a mgl32.Vec3) gfx.Instance {
		mat := s.surface(gfx.MaterialParams{BaseColor: white, GlassIOR: 1.5, Thickness: 1, Absorption: a, Roughness: .1})
		return gfx.Instance{Mesh: q, Material: mat, Transform: mgl32.Translate3D(0, y, 0), Color: white}
	}
	red := pane(6, mgl32.Vec3{0, 3, 3})
	blue := pane(7, mgl32.Vec3{3, 3, 0})
	read := func(panes ...gfx.Instance) mgl32.Vec3 {
		p.Instances = append([]gfx.Instance{floor}, panes...)
		return around(s.settle(3), 48*96+48, 96, 4)
	}
	plain, a, b, both := read(), read(red), read(blue), read(red, blue)
	swapped := read(blue, red)
	t.Log("clear, red, blue, both, reversed", plain, a, b, both, swapped)
	if plain[0] < .05 || a[0] < .7*plain[0] || a[2] > .3*a[0] || b[2] < .7*plain[2] || b[0] > .3*b[2] || both[0] > .3*a[0] || both[2] > .3*b[2] || both.Sub(swapped).Len() > .003 {
		t.Fatal("transmission")
	}
}
