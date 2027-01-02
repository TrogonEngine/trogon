package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanReferenceVolumePaths(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	const side = 16
	native := os.Getenv("TROGON_VOLUME_NATIVE") == "1"
	s := causticStage(t, side, side, Config{HardwareRayQueries: native})
	s.p.Sun = gfx.DirectionalLight{}
	s.looksDown(2)
	panel := matte(0)
	panel.Emissive = mgl32.Vec3{1, 0, 0}
	s.put(shapes.QuadMesh(), panel, mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	trace := func(samples, bounces int, seed uint32) float64 {
		t.Helper()
		f := captureCaustics(t, s, ReferenceSettings{Samples: samples, Bounces: bounces, Seed: seed, VolumePaths: true, SeparatePasses: true, Centred: true, ResetHistory: true})
		if got := s.r.HardwareRayQueriesActive(); got != native {
			t.Fatalf("%d volumes, %d bounces: native traversal %t, want %t", len(s.p.Volumes), bounces, got, native)
		}
		sum := 0.0
		for y := 4; y < 12; y++ {
			for x := 4; x < 12; x++ {
				i := y*side + x
				q, b := f.Pixels[i], f.Passes[i]
				if b.PrimaryMesh != q.Emission || b.Scattering.Sub(q.Indirect).Len() > 1e-5 || b.SecondaryMesh.Len() != 0 {
					t.Fatalf("scattered light counted twice at %d: raw %v %v, %+v", i, q.Emission, q.Indirect, b)
				}
				sum += float64(q.Beauty()[0])
			}
		}
		return sum / 64
	}
	clear := trace(4, 2, 31)
	fog := gfx.Volume{Volume: s.volume(block(t, 2, gfx.VolumePoint{Density: 1})), Transform: mgl32.Translate3D(0, 1, 0).Mul4(mgl32.Scale3D(1.5, .5, 1.5)), Density: 1.1, Albedo: mgl32.Vec3{1e-7, 1e-7, 1e-7}}
	s.p.Volumes = []gfx.Volume{fog}
	var expected float64
	for y := 4; y < 12; y++ {
		for x := 4; x < 12; x++ {
			u := (float64(x) + .5 - side/2) / (side / 2) * math.Tan(.4)
			v := (float64(y) + .5 - side/2) / (side / 2) * math.Tan(.4)
			expected += math.Exp(-1.1*math.Sqrt(1+u*u+v*v)) / 64
		}
	}
	slab := trace(512, 2, 31) / clear
	t.Logf("homogeneous slab %.5f analytic %.5f", slab, expected)
	if !(clear > .9 && math.Abs(slab-expected) < .015) {
		t.Error("free-flight attenuation")
	}
	// An absorbing slab with its density split between two coincident grids
	// has the same optical depth and the same sampled flight distances.
	fog.Density *= .5
	s.p.Volumes = []gfx.Volume{fog, fog}
	if overlap := trace(512, 2, 31) / clear; math.Abs(overlap-slab) > .001 {
		t.Error("overlap", overlap, slab)
	}
	d, err := gfx.NewVolumeData("layered smoke", [3]uint32{2, 2, 2}, mgl32.Vec3{-1, -1, -1}, mgl32.Vec3{1, 1, 1}, func(b [3]uint32, pts *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
		for k := range pts {
			x, y := float64(int(b[0])*8+k%9), float64(int(b[1])*8+k/9%9)
			pts[k].Density = float32(.7 + .28*math.Sin(.65*x+.46*y))
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	fog.Volume = s.volume(d)
	fog.Density = 3
	fog.Albedo = mgl32.Vec3{.87, .87, .87}
	fog.Anisotropy = .35
	s.p.Volumes = []gfx.Volume{fog}
	first := trace(256, 1, 17)
	four := trace(256, 4, 17)
	eight := trace(512, 8, 47)
	reference := trace(1024, 12, 191)
	t.Logf("cloud 1, 4, 8, 12 bounces %.5f %.5f %.5f %.5f", first, four, eight, reference)
	if !(first > 0 && four > 1.25*first && eight > four && reference < clear && math.Abs(eight-reference) < .1*reference) {
		t.Error("cloud transport failed to converge")
	}
}
