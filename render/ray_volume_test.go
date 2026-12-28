package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
	"math"
	"os"
	"testing"
)

func TestVulkanVolumeTransport(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	for _, ref := range []bool{false, true} {
		s := causticStage(t, 64, 64, Config{HardwareRayQueries: os.Getenv("TROGON_VOLUME_NATIVE") == "1"})
		s.p.Sun = gfx.DirectionalLight{}
		s.looksDown(1.5)
		panel := matte(0)
		panel.Emissive = mgl32.Vec3{4, 0, 0}
		if ref {
			s.put(testscene.QuadMesh(), panel, mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
		} else {
			floor := matte(.8)
			floor.Metallic, floor.Roughness = 1, .06
			s.put(testscene.QuadMesh(), floor, mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
			s.put(testscene.CubeMesh(), panel, mgl32.Vec3{0, 4, 0}, mgl32.Vec3{5, .1, 5})
		}
		id := s.volume(block(t, 2, gfx.VolumePoint{Density: 1, Emission: 1}))
		look := func(volumes ...gfx.Volume) mgl32.Vec3 {
			t.Helper()
			s.p.Volumes = volumes
			if ref {
				f := captureCaustics(t, s, ReferenceSettings{Samples: 4, Bounces: 2, ResetHistory: true, Centred: true})
				return f.Pixels[32*64+32].Beauty()
			}
			s.p.Views[0].Lens.Cut = true
			s.settle(1)
			s.p.Views[0].Lens.Cut = false
			return around(s.settle(5), 32*64+32, 64, 2)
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

func TestSmokeScatteringOrders(t *testing.T) {
	s := causticStage(t, 24, 24, Config{})
	s.looksDown(3)
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{1, -.15, 0}, Color: mgl32.Vec3{3, 3, 3}}
	s.put(testscene.QuadMesh(), matte(0), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
	id := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	s.p.Volumes = []gfx.Volume{{Volume: id, Transform: mgl32.Translate3D(0, 1.2, 0), Albedo: mgl32.Vec3{.85, .85, .85}}}
	sample := func(n uint8, density float32) float32 {
		s.r.cfg.VolumeScattering = n
		s.p.Volumes[0].Density = density
		f := captureCaustics(t, s, ReferenceSettings{Samples: 32, Bounces: 1, ResetHistory: true, Centred: true})
		sum := float32(0)
		for y := 8; y < 16; y++ {
			for x := 8; x < 16; x++ {
				sum += f.Pixels[y*24+x].Beauty()[0]
			}
		}
		return sum / 64
	}
	def, one, two, four := sample(0, 2), sample(1, 2), sample(2, 2), sample(4, 2)
	thin := sample(4, .02) - sample(1, .02)
	t.Log("default, one, two, four, thin gain", def, one, two, four, thin)
	if mgl32.Abs(def-one) > .0001 || two <= one || four <= two || four > 3 || thin >= four-one {
		t.Fatal("volume energy")
	}
}
