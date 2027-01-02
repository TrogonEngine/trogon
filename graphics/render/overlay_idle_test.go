package render_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
	"github.com/trogonengine/trogon/graphics/render/scene/screenui"
	"github.com/trogonengine/trogon/graphics/render/scene/worldui"
)

// With RedrawOnChange a renderer rests while nothing changes. The passes that
// draw over the frame wake it when what they show is another thing, and let it
// rest when a game shows the same in each frame.
func TestOverlaysWakeTheRenderer(t *testing.T) {
	dev := null.NewPlugin(null.Config{})
	rp := render.NewPlugin(render.Config{NoBackgroundPrewarm: true, RedrawOnChange: true, Logger: quiet()})
	app := core.NewApp(dev, rp)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	r := rp.Renderer()
	flat, err := scene2d.Register(r)
	if err != nil {
		t.Fatal(err)
	}
	ui, err := screenui.Register(r, negative)
	if err != nil {
		t.Fatal(err)
	}
	panels, err := worldui.Register(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	packets := app.MustResource[*gfx.Packets]()
	needs := func() bool {
		*packets.Back() = gfx.FramePacket{Views: []gfx.View{{Width: 64, Height: 64, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}}}
		packets.Publish()
		need := r.NeedsFrame(packets)
		if err := app.FrameDraw(); err != nil {
			t.Fatal(err)
		}
		return need
	}
	settle := func() {
		t.Helper()
		for range 60 {
			if !needs() {
				return
			}
		}
		t.Fatal("the renderer never rests")
	}

	grey := color.NRGBA{9, 9, 9, 255}
	scene := scene2d.Scene{Camera: scene2d.Camera{Scale: 1}, Sprites: []scene2d.Sprite{{Rect: scene2d.Rect{W: 8, H: 8}, Color: grey, Light: 1}}}
	light := scene2d.Lighting{Ambient: mgl32.Vec3{1, 1, 1}}
	fire := gfx.FramePacket{Billboards: []gfx.Billboard{{HalfSize: mgl32.Vec2{1, 1}, Color: mgl32.Vec4{1, 1, 1, 1}}}}
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	glass := pane(0, 0, 9, 9, 1, 0)
	layer := screenui.Layer{Image: img, Opacity: 1, Panes: []screenui.Pane{glass}}
	panel := panels.NewPanel()
	panel.Center, panel.Right, panel.Up = mgl32.Vec3{0, 0, -2}, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}
	layers := []screenui.Layer{layer}
	show2D := func() { flat.Show(&scene, &light, scene2d.Effects{Packet: &fire}) }
	showUI := func() {
		if err := ui.Show(layers); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		name string
		do   func()
	}{
		{"a 2D scene", show2D},
		{"a sprite that moves", func() { scene.Sprites[0].Rect.X++; show2D() }},
		{"another light", func() { light.Ambient[0] = .5; show2D() }},
		{"a grade", func() { scene.Grade.Contrast = .1; show2D() }},
		{"a particle that moves", func() { fire.Billboards[0].Position[0]++; show2D() }},
		{"only quads", func() { flat.Set([]scene2d.Quad{{Rect: image.Rect(0, 0, 4, 4), Color: grey}}) }},
		{"no quads", func() { flat.Set(nil) }},
		{"a screen", showUI},
		{"another picture in it", func() { layers[0].Changed = true; showUI(); layers[0].Changed = false }},
		{"a fading screen", func() { layers[0].Opacity = .5; showUI() }},
		{"glass that moves", func() { glass.Uniforms[0]++; showUI() }},
		{"a closed screen", func() { layers = nil; showUI() }},
		{"a panel", func() {
			if err := panel.Show(img, nil); err != nil {
				t.Fatal(err)
			}
		}},
		{"a panel that moves", func() { panel.Center[0]++ }},
		{"a hidden panel", func() { panel.Hidden = true }},
		{"a probe", func() { panels.SetProbe(0, 1, 1) }},
	} {
		settle()
		step.do()
		if !needs() {
			t.Errorf("%s does not wake the renderer", step.name)
		}
	}
	if _, err := panels.ProbeDepth(); err != nil {
		t.Error(err)
	}
	// The same again, as a game does it in each frame.
	layers = []screenui.Layer{layer}
	show2D()
	showUI()
	settle()
	for range 3 {
		show2D()
		showUI()
		panels.SetProbe(0, 1, 1)
		if needs() {
			t.Fatal("the same scene and screen wake the renderer")
		}
	}
}
