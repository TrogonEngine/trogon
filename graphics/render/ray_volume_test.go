package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"math"
	"os"
	"testing"
)

func TestVulkanVolumeTransport(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	native := os.Getenv("TROGON_VOLUME_NATIVE") == "1"
	for _, ref := range []bool{false, true} {
		s := causticStage(t, 64, 64, Config{HardwareRayQueries: native})
		s.p.Sun = gfx.DirectionalLight{}
		s.looksDown(1.5)
		panel := matte(0)
		panel.Emissive = mgl32.Vec3{4, 0, 0}
		if ref {
			s.put(shapes.QuadMesh(), panel, mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
		} else {
			floor := matte(.8)
			floor.Metallic, floor.Roughness = 1, .06
			s.put(shapes.QuadMesh(), floor, mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
			s.put(shapes.CubeMesh(), panel, mgl32.Vec3{0, 4, 0}, mgl32.Vec3{5, .1, 5})
		}
		id := s.volume(block(t, 2, gfx.VolumePoint{Density: 1, Emission: 1}))
		look := func(volumes ...gfx.Volume) mgl32.Vec3 {
			t.Helper()
			s.p.Volumes = volumes
			var color mgl32.Vec3
			if ref {
				f := captureCaustics(t, s, ReferenceSettings{Samples: 4, Bounces: 2, ResetHistory: true, Centred: true})
				color = f.Pixels[32*64+32].Beauty()
			} else {
				s.p.Views[0].Lens.Cut = true
				s.settle(1)
				s.p.Views[0].Lens.Cut = false
				color = around(s.settle(5), 32*64+32, 64, 2)
			}
			if got := s.r.HardwareRayQueriesActive(); got != native {
				t.Fatalf("offline %t, %d volumes: native traversal %t, want %t", ref, len(volumes), got, native)
			}
			return color
		}
		center := float32(2.5)
		if ref {
			center = .75
		}
		a := gfx.Volume{Volume: id, Transform: mgl32.Translate3D(0, center, 0).Mul4(mgl32.Scale3D(1, .5, 1)), Albedo: mgl32.Vec3{1e-6, 1e-6, 1e-6}}
		b := a
		b.Transform = mgl32.Translate3D(0, .1, 0).Mul4(a.Transform)
		b.Emission = mgl32.Vec3{0, 2, 0}
		open, smoke, both, reverse := look(), look(a), look(a, b), look(b, a)
		t.Logf("offline %t native %t open %v smoke %v overlapping %v swapped %v", ref, s.r.rt.native.active, open, smoke, both, reverse)
		if !(open[0] > 2 && within(smoke[0]/open[0], 1/math.E, .03) && within(both[0]/open[0], 1/(math.E*math.E), .025) && both[1] > .3 && both.Sub(reverse).Len() < .025) {
			t.Error("unexpected volume transfer")
		}
		if ref {
			a.Albedo = mgl32.Vec3{.7, .7, .7}
			s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{0, 0, 4}}
			beam := look(a)
			t.Logf("illuminated %v", beam)
			if !(beam[2] > smoke[2]+.1 && beam[2] < .7) {
				t.Error("expected in-scattered sunlight")
			}
		}
	}
}

// Smoke in sunlight gets brighter with each scattering event, toward what
// free flights through the same smoke find.
func TestSmokeScatteringOrders(t *testing.T) {
	const n = 24
	s := causticStage(t, n, n, Config{})
	s.looksDown(3)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -.15, 0}, Color: mgl32.Vec3{3, 3, 3}, Shadows: true}
	s.put(shapes.QuadMesh(), matte(0), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
	id := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	s.p.Volumes = []gfx.Volume{{Volume: id, Transform: mgl32.Translate3D(0, 1.2, 0), Albedo: mgl32.Vec3{.85, .85, .85}}}
	sample := func(orders int, density float32, c ReferenceSettings) float32 {
		s.r.cfg.VolumeScatteringOrders = orders
		s.p.Volumes[0].Density = density
		c.ResetHistory, c.Centred = true, true
		f := captureCaustics(t, s, c)
		sum := float32(0)
		for y := 8; y < 16; y++ {
			for x := 8; x < 16; x++ {
				sum += f.Pixels[y*n+x].Beauty()[0]
			}
		}
		return sum / 64
	}
	march := ReferenceSettings{Samples: 128, Bounces: 1}
	one, two, four, eight := sample(0, 2, march), sample(2, 2, march), sample(4, 2, march), sample(8, 2, march)
	thin := sample(4, .02, march) - sample(0, .02, march)
	flights := func(bounces int) float32 {
		return sample(0, 2, ReferenceSettings{Samples: 512, Bounces: bounces, VolumePaths: true})
	}
	first, second, fourth, eighth := flights(1), flights(2), flights(4), flights(8)
	t.Logf("events 1, 2, 4, 8: %.4f %.4f %.4f %.4f, free flights %.4f %.4f %.4f %.4f, gain in thin smoke %.5f", one, two, four, eight, first, second, fourth, eighth, thin)
	if two <= one || four <= two || eight <= four || thin < 0 || thin > .1*(four-one) {
		t.Error("the events do not add up")
	}
	// The march's own first event is up to a tenth too bright in smoke this
	// dense, with or without the others. Compare what the others add to it.
	if !within(one/first, 1, .1) {
		t.Error("the march and free flights differ after one event")
	}
	for i, pair := range [][2]float32{{two / one, second / first}, {four / one, fourth / first}, {eight / one, eighth / first}} {
		if !within(pair[0]/pair[1], 1, .03) {
			t.Error("the march and free flights differ in the gain of events", 2<<i)
		}
	}
}
