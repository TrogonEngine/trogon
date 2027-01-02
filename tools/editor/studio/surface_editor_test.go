package studio

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func surfacePanel(t *testing.T) (*studio, func(string), uuid.UUID) {
	t.Helper()
	e, click := projectPanel(t)
	root := filepath.Join(e.root, "assets")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	meta := bake.Meta{GUID: assets.NewGUID(), SchemaVersion: 1, Importer: "material"}
	data, err := meta.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"test.material.meta": data, "test.material": []byte(`{"schema_version":1,"metallic":0,"base_color":[0.25,0.1,0.2,1]}`)} {
		if err = os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	id := uuid.UUID(meta.GUID)
	e.openSurface(id)
	if e.surfaceEditor == nil {
		t.Fatal(e.status)
	}
	return e, func(name string) { t.Helper(); click("surface/" + name) }, id
}

func TestSurfaceEditor(t *testing.T) {
	e, click, id := surfacePanel(t)
	click("add")
	click("function")
	click("add")
	click("connect")
	click("slot")
	click("connect")
	u := e.surfaceEditor
	if c := u.doc.Values().BaseColor; c != [4]float32{.75, .75, .2, 1} {
		t.Fatal(c, u.message)
	}
	click("new")
	click("node/1")
	click("adjust/1")
	if c := u.doc.Values().BaseColor; c[0] != .7 || c[1] != .7 {
		t.Fatal(c, u.message)
	}
	click("instance")
	if u.doc.Values().BaseColor[0] != .75 {
		t.Fatal("override leaked")
	}
	click("undo")
	click("close")
	if e.surfaceEditor == nil || !e.unsaved() {
		t.Fatal("discarded edits")
	}
	click("save")
	click("close")
	if e.surfaceEditor != nil {
		t.Fatal("close failed")
	}
	e.openSurface(id)
	if v := e.surfaceEditor; v == nil || v.doc.Values().BaseColor[0] != .7 || v.doc.Graph().Active != 1 {
		t.Fatal("lost graph")
	}
	click("node/1")
	click("inherit")
	if e.surfaceEditor.doc.Values().BaseColor[0] != .75 {
		t.Fatal("missing inheritance")
	}
}

func TestVulkanMaterialPreview(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	e, click, _ := surfacePanel(t)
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
	defer e.surfaceLayer.release()
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	sample := func() byte {
		p := &gfx.FramePacket{}
		if !e.machineViewport(r, p, image.Rect(0, 0, 96, 96)) {
			t.Fatal(e.surfaceEditor.message)
		}
		p.Views[0].Target = gfx.TargetOffscreen
		if err = r.PrewarmMaterials(); err != nil {
			t.Fatal(err)
		}
		for range 100 {
			if err = r.PrewarmFrame(p); err != nil {
				t.Fatal(err)
			}
			if !r.Settled(0).Incomplete {
				break
			}
		}
		img := image.NewNRGBA(image.Rect(0, 0, 96, 96))
		if err = r.ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
		return img.NRGBAAt(48, 48).R
	}
	a := sample()
	click("add")
	click("function")
	click("add")
	click("connect")
	b := sample()
	click("undo")
	c := sample()
	t.Log("red before, inverted, undo", a, b, c)
	if int(b)-int(a) < 15 || c != a {
		t.Fatal("stale GPU preview")
	}
	click("weather")
	wet := sample()
	click("weather")
	sample()
	click("weather")
	if wet == a || sample() != a {
		t.Fatal("weather preview did not change and restore the material", wet, a)
	}
}

func TestSurfaceWeather(t *testing.T) {
	e, click, id := surfacePanel(t)
	u := e.surfaceEditor
	for i := 1; i <= 3; i++ {
		click("weather")
		if u.weather != i%3 || u.doc.Dirty() {
			t.Fatal("preview altered document")
		}
	}
	click("add")
	for range surfaceSlots {
		if surfaceSlots[u.slot] == "weather_exposure" {
			break
		}
		click("slot")
	}
	click("connect")
	if v, _ := surfaceSlotValue(u.doc.Values(), "weather_exposure"); v != .25 {
		t.Fatal("missing mask", u.message)
	}
	click("save")
	click("close")
	e.openSurface(id)
	if e.surfaceEditor == nil {
		t.Fatal(e.status)
	}
	if v, _ := surfaceSlotValue(e.surfaceEditor.doc.Values(), "weather_exposure"); v != .25 {
		t.Fatal("lost shelter setting")
	}
}

// A graph written in the surface field stays when a toggle changes the
// rest of the field, and one in the graph field is not copied into it.
func TestSurfaceTogglesKeepTheGraph(t *testing.T) {
	e, click, id := surfacePanel(t)
	e.closeSurface(true)
	p := filepath.Join(e.root, "assets", "test.material")
	if err := os.WriteFile(p, []byte(`{"schema_version":1,"surface":{"nodes":[{"Op":"u"},{"Op":"invert","Inputs":[1]}],"outputs":{"roughness":2}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	e.openSurface(id)
	if e.surfaceEditor == nil {
		t.Fatal(e.status)
	}
	doc := e.surfaceEditor.doc
	for _, name := range []string{"tile", "tri", "detail", "toon", "scale"} {
		click(name)
		if s := doc.Surface(); len(s.Nodes) != 2 || s.Outputs["roughness"] != 2 {
			t.Fatalf("%s dropped the graph: %+v", name, s)
		}
	}
	if s := doc.Surface(); !s.Stochastic || !s.Triplanar || s.Detail == 0 || s.ToonSteps == 0 || s.UVScale != 2 {
		t.Fatalf("toggles %+v", s)
	}
	click("save")
	e.closeSurface(false)
	e.openSurface(id)
	if s := e.surfaceEditor.doc.Surface(); len(s.Nodes) != 2 || !s.Stochastic {
		t.Fatalf("saved %+v", s)
	}
}
