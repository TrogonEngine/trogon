package studio

import (
	"bytes"
	"image"
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func TestCameraPanel(t *testing.T) {
	e, click := projectPanel(t)
	e.openCamera()
	if e.previewDoc == nil {
		t.Fatal(e.status)
	}
	for _, field := range []string{"add", "priority+", "center0+", "shape", "extent1+", "blend+", "warmth+", "ev+", "focal+", "stop-", "auto", "meter+", "lut", "output-", "save"} {
		click("preview/" + field)
	}
	if e.previewDoc.dirty {
		t.Fatal(e.previewDoc.message)
	}
	click("preview/close")
	e.openCamera()
	file, err := render.LoadCamera(e.previewDoc.original)
	if err != nil || len(file.Volumes) != 2 || file.Volumes[1].Priority != 2 || file.Volumes[1].HalfExtents[1] != 1.25 || !file.Camera.UseLUT || file.Camera.LUT[8][0] >= .5 {
		t.Fatal(err, file)
	}
}

func TestVulkanCameraPanel(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	e, click := projectPanel(t)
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
	defer e.cameraLayer.release()
	original := render.PostProcess{Tint: .13}
	if err = r.SetPostProcess(original); err != nil {
		t.Fatal(err)
	}
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	sample := func() []byte {
		p := &gfx.FramePacket{}
		if !e.machineViewport(r, p, image.Rect(0, 0, 160, 96)) {
			t.Fatal(e.previewDoc.message)
		}
		p.Views[0].Target = gfx.TargetOffscreen
		for i := 0; ; i++ {
			if err := r.PrewarmFrame(p); err != nil {
				t.Fatal(err)
			}
			if !r.Settled(0).Incomplete {
				break
			}
			if i == 100 {
				t.Fatal("preview did not settle")
			}
		}
		img := make([]byte, 160*96*4)
		if err := r.ReadView(0, img); err != nil {
			t.Fatal(err)
		}
		return img
	}
	e.openCamera()
	first := sample()
	i := 4 * (48*160 + 80)
	if first[i] <= first[i+1] {
		t.Fatal("no red subject", first[i:i+4])
	}
	click("preview/ev-")
	click("preview/ev-")
	click("preview/ev-")
	edited := sample()
	if edited[i] >= first[i] {
		t.Fatal("volume failed to darken camera preview", first[i], edited[i])
	}
	click("preview/save")
	click("preview/close")
	e.machineViewport(r, &gfx.FramePacket{}, image.Rectangle{})
	if base, volumes := r.PostProcessSettings(); base != original || len(volumes) != 0 {
		t.Fatal("preview modified scene settings")
	}
	e.openCamera()
	if !bytes.Equal(edited, sample()) {
		t.Fatal("reopening camera changed output")
	}
	e.previewDoc.step(10)
	if bytes.Equal(edited, sample()) {
		t.Fatal("preview did not move")
	}
	t.Log("red channel before and after -0.75 EV", first[i], edited[i])
}
