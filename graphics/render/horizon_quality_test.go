package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// Look down on a straight step. The mean AO on the floor should recover
// smoothly with distance from the edge. Fixed radial taps leave visible
// rings even after averaging all temporal rotations.
func TestVulkanHorizonFalloff(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	const n = 256
	s := newStageOnDevice(t, contactReadback{dev}, n, n, Config{Preset: "Default", AntiAliasing: AATemporal, DisableRayTracing: true})
	s.looksDown(2)
	m := s.mesh(plate())
	p := s.p
	p.Environment.NoAO = false
	p.Environment.AO = gfx.AmbientOcclusion{Horizon: true, Radius: .47, Strength: 1.38, Bias: .009}
	for _, at := range []mgl32.Mat4{mgl32.Scale3D(4, 1, 4), mgl32.Translate3D(-1, .075, 0).Mul4(mgl32.Scale3D(2, 1, 4))} {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: m, Transform: at, Color: mgl32.Vec4{1, 1, 1, 1}})
	}
	raw := make([]byte, n*n*4)
	var mean [64]float64
	for frame := 1; frame <= 17; frame++ {
		p.Frame = uint64(frame)
		s.finish()
		if frame == 1 {
			continue
		}
		if err := dev.ReadTextureRegion(s.r.views[0].ao, n, n, raw); err != nil {
			t.Fatal(err)
		}
		for y := n/2 - 32; y < n/2+32; y++ {
			for x := range mean {
				mean[x] += float64(raw[(y*n+n/2+x)*4]) / (16 * 64)
			}
		}
	}
	var roughness float64
	for i := 3; i < 32; i++ {
		roughness += math.Abs(mean[i-1] - 2*mean[i] + mean[i+1])
	}
	t.Logf("AO floor profile %.2f, total second difference %.2f", mean, roughness)
	if mean[3] > 220 || mean[63] < 249 || roughness > 25 {
		t.Fatal("missing occlusion or visible radial bands")
	}
}
