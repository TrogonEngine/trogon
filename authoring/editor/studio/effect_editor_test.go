package studio

import (
	"bytes"
	"image"
	"os"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func TestEffectsPanel(t *testing.T) {
	e, click := projectPanel(t)
	e.openEffects()
	if e.previewDoc == nil {
		t.Fatal(e.status)
	}
	click("preview/copy")
	click("preview/source")
	click("preview/tick+")
	click("preview/key+")
	click("preview/lifetime+")
	click("preview/lift-")
	click("preview/gravity-")
	click("preview/trail+")
	click("preview/depth")
	click("preview/close")
	if e.previewDoc == nil || !e.unsaved() {
		t.Fatal("lost edit")
	}
	click("preview/save")
	data, err := e.previewDoc.encode()
	if err != nil || e.previewDoc.dirty {
		t.Fatal(err, e.previewDoc.message)
	}
	click("preview/close")
	e.openEffects()
	b, err := e.previewDoc.encode()
	if err != nil || !bytes.Equal(data, b) {
		t.Fatal(err, "did not round trip")
	}
	click("preview/weight-")
	click("preview/save")
	if e.previewDoc.dirty {
		t.Fatal(e.previewDoc.message)
	}
}
func TestVulkanEffectsPanel(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	e, click := projectPanel(t)
	e.openEffects()
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{AntiAliasing: render.AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true, ShadowSize: 128, ProbeSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	sample := func() []byte {
		p := &gfx.FramePacket{}
		if !e.machineViewport(r, p, image.Rect(0, 0, 128, 128)) {
			t.Fatal(e.previewDoc.message)
		}
		p.Views[0].Target = gfx.TargetOffscreen
		for range 100 {
			if err = r.PrewarmFrame(p); err != nil {
				t.Fatal(err)
			}
			if !r.Settled(0).Incomplete {
				break
			}
		}
		var cost time.Duration
		for range 5 {
			rows, err := r.ProfileFrame(p)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Name == "particle simulation" {
					cost += row.GPU
				}
			}
		}
		stats, err := r.ReadEffectStats(0)
		if err != nil || len(stats) != 1 || stats[0].Visible == 0 || stats[0].PixelArea == 0 || cost <= 0 {
			t.Fatal(stats, cost, err)
		}
		t.Logf("seed %d at %d, %d visible of %d, projected area %.2fx, mean simulation %s", p.GPUEmitters[0].Seed, p.Tick, stats[0].Visible, p.GPUEmitters[0].Count, float64(stats[0].PixelArea)/(128*128), cost/5)
		img := make([]byte, 128*128*4)
		if err = r.ReadView(0, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	start := sample()
	click("preview/tick+")
	if bytes.Equal(start, sample()) {
		t.Fatal("no motion")
	}
	click("preview/tick-")
	if !bytes.Equal(start, sample()) {
		t.Fatal("nondeterministic")
	}
	for range 4 {
		click("preview/clip+")
		if bytes.Equal(start, sample()) {
			t.Fatal("no change")
		}
	}
}
