package render

import (
	"crypto/sha256"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// Offscreen frame throughput including submission and a final GPU drain.
// Hash the last image outside the timer to compare equal-length runs.
func BenchmarkPrecomputedFrame(b *testing.B) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		b.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		b.Fatal(err)
	}
	defer dev.Close()
	for _, name := range []string{"CPUClusters", "GPUClusters"} {
		b.Run(name, func(b *testing.B) {
			gpu := name == "GPUClusters"
			r, err := New(dev, Config{LocalLights: 256, GPUClusters: gpu, ShadowSize: 64, ProbeSize: 16, NoBackgroundPrewarm: true})
			if err != nil {
				b.Fatal(err)
			}
			defer r.Close()
			if err := r.PrewarmBuiltins(); err != nil {
				b.Fatal(err)
			}
			quad := &gfx.MeshData{Label: "panel", Vertices: []float32{
				-.48, -.48, 0, 0, 0, 1, .48, -.48, 0, 0, 0, 1, .48, .48, 0, 0, 0, 1, -.48, .48, 0, 0, 0, 1,
			}, Indices: []uint32{0, 1, 2, 0, 2, 3}}
			mesh, err := r.CreateMesh(quad)
			if err != nil {
				b.Fatal(err)
			}
			p := packet([]gfx.MeshID{mesh}, 24*14)
			p.Views[0].Width, p.Views[0].Height = 1920, 1080
			p.Views[0].Proj = gfx.PerspectiveReverseZ(1, 16./9, .1)
			p.Lights = clusterPacketForBudget(256).Lights
			sparse := os.Getenv("TG_SPARSE_LIGHT") == "1"
			fixed := os.Getenv("TG_FIXED_LIGHTS") == "1"
			// Point light 136 is at z=-9, within range of the panels at
			// z=-12. Both its cluster coverage and visible pixels must move.
			const movingLight = 8*16 + 8
			if sparse {
				p.Lights[movingLight].Intensity = 16
			}
			for i := range p.Instances {
				p.Instances[i].Transform = mgl32.Translate3D(float32(i%24)-11.5, float32(i/24)-6.5, -12)
			}
			draw := func() {
				p.Frame++
				if fixed {
					// Geometry still moves. Lighting can stay resident.
					p.Views[0].View = mgl32.Ident4()
					p.Instances[7*24+12].Transform = mgl32.Translate3D(.5+float32(p.Frame%2)*.25, .5, -12)
				} else if sparse {
					p.Views[0].View = mgl32.Ident4()
					p.Lights[movingLight].Position[0] = float32(p.Frame%2)*4 - 2
				} else {
					p.Views[0].View = mgl32.Translate3D(float32(p.Frame%100)*.01, 0, 0)
				}
				if err := r.Render(p); err != nil {
					b.Fatal(err)
				}
			}
			for range 30 {
				draw()
			}
			if err := dev.Wait(r.last); err != nil {
				b.Fatal(err)
			}
			if gpu {
				stats := r.GPUClusterStats()
				if (fixed && stats.Reused != 1) || (!fixed && stats.Dispatched != 1) {
					b.Fatalf("unexpected GPU clustering stats %+v", stats)
				}
			}
			b.ResetTimer()
			for range b.N {
				draw()
			}
			if err := dev.Wait(r.last); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
			pixels := make([]byte, 1920*1080*4)
			if err := r.ReadView(0, pixels); err != nil {
				b.Fatal(err)
			}
			var hi byte
			for i := 0; i < len(pixels); i += 4 {
				hi = max(hi, pixels[i])
			}
			if hi == 0 {
				b.Fatal("unlit frame")
			}
			b.Logf("frame %d sha256 %x", p.Frame, sha256.Sum256(pixels))
		})
	}
}
