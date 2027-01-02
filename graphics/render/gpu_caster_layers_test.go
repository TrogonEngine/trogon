package render

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestCasterLayerCapacity(t *testing.T) {
	// Harbor delivery at the first crossing of 16 MiB, with medium
	// batches enabled. Each of the 34 batches occupies one draw slot.
	const (
		out   = 55 * 3239 * instanceStride
		args  = 55 * 34 * casterDrawBytes
		exact = out + args + gpuCasterLayersSize
		full  = ^uint64(0)
	)
	var g casterLayers
	for _, tc := range []struct {
		name          string
		binding, free uint64
		ok            bool
	}{
		{"above half budget", full, full, true},
		{"fits exactly", out, exact, true},
		{"unaligned limits", out + 3, exact + 3, true},
		{"short on headroom", full, exact - 1, false},
		{"binding too small", out - 1, full, false},
		{"no memory", full, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x, y, ok := g.capacity(out, args, tc.binding, tc.free)
			if ok != tc.ok {
				t.Fatalf("capacity = (%d, %d, %v), want fit %v", x, y, ok, tc.ok)
			}
			if ok && (x < out || y < args || (x|y)&3 != 0 || max(x, y) > tc.binding ||
				x+y+gpuCasterLayersSize > min(tc.free, uint64(casterLayerBudget))) {
				t.Fatalf("invalid buffer sizes %d, %d", x, y)
			}
		})
	}
	if _, _, ok := g.capacity(casterLayerBudget, args, full, full); ok {
		t.Fatal("argument buffer and uniform must count toward the budget")
	}
	if _, _, ok := g.capacity(full, full, full, full); ok {
		t.Fatal("overflowing request accepted")
	}
	x, y, ok := g.capacity(12<<20, 40000, full, full)
	if !ok || x != 16<<20 || y != 65536 {
		t.Fatalf("normal growth = (%d, %d, %v)", x, y, ok)
	}
	g.outBytes, g.argBytes = x, y
	x, y, ok = g.capacity(out, args, full, full)
	if !ok || x <= out || y != g.argBytes || x+y+gpuCasterLayersSize > casterLayerBudget {
		t.Fatalf("constrained growth = (%d, %d, %v)", x, y, ok)
	}
	g.outBytes, g.argBytes = x, y
	x, y, ok = g.capacity(1024, y+4, full, full)
	if !ok || x != g.outBytes || y <= g.argBytes {
		t.Fatalf("argument growth lost existing capacity (%d, %d, %v)", x, y, ok)
	}
}

// Compare the same depth tiles with the legacy serial GPU path. A moving
// occluder above the camera changes the floor only through its shadow.
func TestVulkanCasterLayers(t *testing.T) { testVulkanCasterLayers(t, false) }

func TestVulkanCountedShadows(t *testing.T) { testVulkanCasterLayers(t, true) }

func testVulkanCasterLayers(t *testing.T, counted bool) {
	t.Helper()
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	s := newStage(t, 128, 128, Config{VirtualShadows: true, GPUShadowCulling: true, NoShadowCache: true, AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Color: white, Transform: mgl32.Translate3D(0, -.1, 0).Mul4(mgl32.Scale3D(3, .1, 3))})
	if counted {
		if !s.r.packedShadows.enabled {
			t.Skip("requires Vulkan counted draws")
		}
		// Distinct meshes keep the individual batches below casterLanes.
		// Cross multiple 256-lane groups and leave a short tail.
		for range 18 {
			small := s.mesh(shapes.CubeMesh())
			for range 45 {
				p.Instances = append(p.Instances, gfx.Instance{Mesh: small, Color: white, Transform: mgl32.Translate3D(500, 6, 0)})
			}
		}
	}
	// Full layouts retain independent material state. Include a visible
	// instance in each list and compare against the per-layer path.
	if counted {
		for _, desc := range []gfx.MaterialDesc{
			{Wind: gfx.WindBend{Sway: .12}, Params: gfx.MaterialParams{BaseColor: white, Roughness: 1}},
			{Alpha: gfx.AlphaMask, Params: gfx.MaterialParams{BaseColor: white, AlphaCutoff: .5, Roughness: 1}},
		} {
			mat, err := s.r.CreateMaterial(&desc)
			if err != nil {
				t.Fatal(err)
			}
			for range 4 {
				p.Instances = append(p.Instances, gfx.Instance{Mesh: s.mesh(shapes.CubeMesh()), Material: mat, Color: white, Transform: mgl32.Translate3D(500, 6, 0)})
			}
		}
	}
	largeStart := len(p.Instances)
	mesh := s.mesh(shapes.CubeMesh())
	for range gpuCasterMinBatch {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Color: white, Transform: mgl32.Translate3D(500, 6, 0)})
	}
	for _, x := range []float32{-1.45, 1.45} {
		p.Lights = append(p.Lights, gfx.Light{Type: gfx.LightSpot, Position: mgl32.Vec3{x, 8, 0}, Direction: mgl32.Vec3{0, -1, 0}, Outer: .19, Color: white.Vec3(), Intensity: 80, Range: 16, Shadows: true, Radius: -1})
	}
	var previous []byte
	for _, x := range []float32{-1.45, 1.45, 500} {
		p.Instances[1].Transform = mgl32.Translate3D(x, 6, 0).Mul4(mgl32.Scale3D(.13, .13, .13))
		if counted {
			// Exercise a small caster in the last group independently of the
			// first one. Missing the tail must differ from the serial image.
			p.Instances[largeStart-1].Transform = mgl32.Translate3D(x, 6, -.4).Mul4(mgl32.Scale3D(.14, .12, .18))
			p.Instances[largeStart-5].Transform = mgl32.Translate3D(-x, 6, 0).Mul4(mgl32.Scale3D(.1, .15, .1))
			p.Instances[largeStart-9].Transform = mgl32.Translate3D(-x, 6, -.4).Mul4(mgl32.Scale3D(.24, .12, .22))
			p.Instances[largeStart].Transform = mgl32.Translate3D(-x, 6, .4).Mul4(mgl32.Scale3D(.25, .2, .15))
		}
		s.r.gpuCasters.layers.failed = false
		p.Frame++
		got := s.draw().Pix
		if st := s.r.GPUShadowStats(); st.Layers < 2 || st.Dispatches != 1 {
			t.Fatalf("missing layer dispatch: %+v", st)
		}
		if counted {
			if len(s.r.packedShadows.large) != 1 || s.r.packedShadows.large[0].baseVertex == 0 {
				t.Fatalf("large batch missing from packed geometry: %v", s.r.packedShadows.large)
			}
			if st := s.r.GPUShadowStats(); st.PackedCandidates != 819 || st.PackedGroups != 6 || len(s.r.packedShadows.bindings) != 2 {
				t.Fatalf("counted path inactive: %+v", st)
			}
		}
		s.r.gpuCasters.layers.failed = true
		p.Frame++
		ref := s.draw().Pix
		if st := s.r.GPUShadowStats(); st.Dispatches != st.Layers || st.Layers < 2 || st.PackedGroups != 0 {
			t.Fatalf("missing serial reference: %+v", st)
		}
		if !bytes.Equal(got, ref) {
			t.Fatalf("grouped shadow differs at x=%v", x)
		}
		if bytes.Equal(got, previous) {
			t.Fatalf("no change after moving occluder to x=%v", x)
		}
		previous = got
	}
}
