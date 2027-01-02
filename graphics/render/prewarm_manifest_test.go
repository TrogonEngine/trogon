package render

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPrewarmManifest(t *testing.T) { checkManifest(t, false) }
func TestVulkanPrewarmManifest(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	checkManifest(t, true)
}
func checkManifest(t *testing.T, native bool) {
	var manifest []PrewarmEntry
	var cold uint64
	var image []byte
	for trial := range 2 {
		var dev gfx.Device
		if native {
			d, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
			if err != nil {
				t.Fatal(err)
			}
			dev = d
		} else {
			dev = null.New(null.Config{})
		}
		r, err := New(dev, Config{Logger: quietLogger(), ShadowSize: 128, ProbeSize: 16, NoBackgroundPrewarm: true, AntiAliasing: AAOff, DisableRayTracing: true})
		if err != nil {
			t.Fatal(err)
		}
		id, err := r.CreateMesh(shapes.CubeMesh())
		if err != nil {
			t.Fatal(err)
		}
		p := packet([]gfx.MeshID{id}, 1)
		p.Instances[0].Transform = mgl32.Translate3D(0, 0, -4)
		startup := time.Now()
		if trial == 1 {
			stale, err := r.PrewarmManifest(manifest)
			if err != nil || stale != 0 {
				t.Fatal("replay", stale, err)
			}
		}
		load := time.Since(startup)
		if err = r.BeginPrewarmRecording(); err != nil {
			t.Fatal(err)
		}
		first := time.Now()
		for i := range 8 {
			if err = r.Render(p); err != nil {
				t.Fatal(err)
			}
			if !r.lastIncomp {
				break
			}
			waitSettled(t, r.Pipelines())
			if i == 7 {
				t.Fatal("incomplete")
			}
		}
		firstFrame := time.Since(first)
		entries := r.EndPrewarmRecording()
		if native {
			var costs [40]time.Duration
			for j := range costs {
				p.Frame++
				begin := time.Now()
				if err = r.Render(p); err != nil {
					t.Fatal(err)
				}
				costs[j] = time.Since(begin)
			}
			slices.Sort(costs[:])
			t.Log("trial", trial, "prewarm time", load, "first settled render", firstFrame, "following CPU p95", costs[37])
		}
		stats := r.cache.Stats()
		t.Log("trial", trial, "bound", len(entries), "compiled in frame", stats.InFrame, "prewarmed", stats.Prewarmed)
		if len(entries) < 3 {
			t.Fatal("no manifest")
		}
		pixels := make([]byte, 64*32*4)
		if native {
			if err = r.ReadView(0, pixels); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}
		if trial == 0 {
			image = pixels
			cold = stats.InFrame
			if err = json.Unmarshal(raw, &manifest); err != nil {
				t.Fatal(err)
			}
		} else {
			// The first frames of a cold start may draw with a general
			// program while a simpler one is built. The replay has both.
			known := make(map[string]bool)
			for _, e := range manifest {
				b, _ := json.Marshal(e)
				known[string(b)] = true
			}
			for _, e := range entries {
				if b, _ := json.Marshal(e); !known[string(b)] {
					t.Errorf("the replay binds a pipeline that was not recorded: %s", b)
				}
			}
			if !bytes.Equal(image, pixels) || stats.Prewarmed == 0 || stats.InFrame != 0 && stats.InFrame >= cold {
				t.Fatal("replay changed output or compilation")
			}
			k := entries[0].Key
			program := r.cache.programs[k.Shader]
			src := program.src
			program.src.WGSL += "\n// changed"
			if stale, _ := r.PrewarmManifest(entries[:1]); stale != 1 {
				t.Fatal("source drift ignored")
			}
			program.src = src
			program.src.BindGroupLayouts = append([]gfx.BindGroupLayoutID{r.lay.frame}, src.BindGroupLayouts...)
			if stale, _ := r.PrewarmManifest(entries[:1]); stale != 1 {
				t.Fatal("layout drift ignored")
			}
			program.src = src
		}
		if err = r.Close(); err != nil {
			t.Fatal(err)
		}
		if err = dev.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
