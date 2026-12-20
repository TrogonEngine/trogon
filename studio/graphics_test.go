package studio

import (
	"encoding/json"
	"runtime"
	"testing"

	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/editor/project/launch"
	"github.com/trogonengine/editor/project/module"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/null"
)

type graphicsState [3]bool

func (s *graphicsState) SetPreset(string) error { return nil }

func (s *graphicsState) SetGraphicsFeatures(rays, geometry, textures bool) error {
	*s = graphicsState{rays, geometry, textures}
	return nil
}

func TestGraphicsSettingsApplyToViewportAndPlayer(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.RendererPages()
	var live graphicsState
	e.graphics = &live
	click("project")
	click("settings/settings")
	click("project/modules")
	click("project/choose/Ray tracing and streaming")
	for _, id := range []string{"hardware_ray_queries", "geometry_streaming", "virtual_textures"} {
		for range 2 {
			click("project/module/render.features/" + id + "/add")
		}
	}
	if live != (graphicsState{}) {
		t.Fatal("draft changed viewport")
	}
	click("project/apply")
	if live != (graphicsState{true, true, true}) {
		t.Fatal("viewport", live, e.draft)
	}
	_, cfg, err := launch.ConfigFor(e.shared.Values, runtime.GOOS, nil)
	if err != nil || !cfg.HardwareRayQueries || !cfg.GeometryStreaming || !cfg.VirtualTextures {
		t.Fatal("player", cfg, err)
	}
}

func TestViewportRendererReplacement(t *testing.T) {
	settings := project.DefaultSettings()
	settings.Modules = module.Values{"render.features": json.RawMessage(`{"hardware_ray_queries":true,"geometry_streaming":true,"virtual_textures":true}`)}
	e := &studio{shared: &project.FileSettings{Values: settings}}
	for i := range 2 {
		d := null.New(null.Config{})
		defer d.Close()
		r, err := render.New(d, render.Config{ShadowSize: 64, ProbeSize: 16})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if err = e.bindGraphics(r); err != nil {
			t.Fatal(err)
		}
		if rays, geo, vt := r.GraphicsFeatures(); !rays || !geo || !vt || r.Preset() != "Default" {
			t.Fatalf("renderer %d did not receive settings", i)
		}
	}
	if err := e.bindGraphics(nil); err != nil || e.graphics != nil {
		t.Fatal("stale renderer after loss", err)
	}
}
