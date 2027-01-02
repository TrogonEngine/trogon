package studio

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"image"
	"os"
	"testing"
)

func TestVulkanPixelInspector(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	e, click := projectPanel(t)
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{AntiAliasing: render.AAOff, ShadowSize: 128, ProbeSize: 16, NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	cube, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	e.graphics = r
	e.frameReport = frameReport{open: true, owner: r}
	click("gpu/inspect")
	d := e.frameReport.inspect
	p := &gfx.FramePacket{Views: []gfx.View{{Width: 80, Height: 60, Target: gfx.TargetPanel, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 4.0/3, .1)}}, Instances: []gfx.Instance{{Mesh: cube, MotionID: 1, Color: mgl32.Vec4{1, .3, .1, 1}, Transform: mgl32.Translate3D(0, 0, -4)}}, Lights: []gfx.Light{{}, {Position: mgl32.Vec3{0, 1, -1}, Range: 6, Color: mgl32.Vec3{1, 1, 1}, Intensity: 4}}}
	d.capture(r, p)
	if d.issue != nil {
		t.Fatal(d.issue)
	}
	if d.frame.Pixels[d.index].Object != 1 || d.frame.MeshBytes[0] == 0 || d.frame.LightSlots[0] != 1 {
		t.Fatal(d.frame.Pixels[d.index])
	}
	for i := range displays {
		d.mode = i
		d.img = nil
		e.paint(image.Pt(960, 600))
		if d.img == nil {
			t.Fatal(i)
		}
	}
	e.hit(d.bounds.Min, image.Pt(960, 600), false)
	if d.frame.Pixels[d.index].Object != 0 {
		t.Fatal("background selection")
	}
	p.Instances[0].Transform[12] = .2
	click("inspect/again")
	d.capture(r, p)
	if d.issue != nil || d.frame.Pixels[d.index].Motion[0] >= -1 {
		t.Fatal(d.issue, "motion")
	}
	click("inspect/back")
	if e.frameReport.inspect != nil {
		t.Fatal("retained inspector")
	}
}
