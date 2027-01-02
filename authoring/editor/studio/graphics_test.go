package studio

import (
	"encoding/json"
	"runtime"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

type graphicsState struct {
	scene    render.SceneOptions
	features [3]bool
	gi       render.GIConfig
}

func (s *graphicsState) SetSceneOptions(o render.SceneOptions) error { s.scene = o; return nil }

func (s *graphicsState) SetDynamicGI(cfg render.GIConfig) error {
	s.gi = cfg
	return nil
}

func (s *graphicsState) SetPreset(string) error { return nil }

func (s *graphicsState) SetGraphicsFeatures(rays, geometry, textures bool) error {
	s.features = [3]bool{rays, geometry, textures}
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
	if live.features != ([3]bool{true, true, true}) {
		t.Fatal("viewport", live, e.draft)
	}
	_, cfg, err := launch.ConfigFor(e.shared.Values, runtime.GOOS, nil)
	if err != nil || !cfg.HardwareRayQueries || !cfg.GeometryStreaming || !cfg.VirtualTextures {
		t.Fatal("player", cfg, err)
	}
}

func TestViewportRendererReplacement(t *testing.T) {
	settings := project.DefaultSettings()
	settings.Modules = module.Values{
		"render.features": json.RawMessage(`{"hardware_ray_queries":true,"geometry_streaming":true,"virtual_textures":true}`),
		"render.gi":       json.RawMessage(`{"enabled":true,"probe_budget":16}`),
	}
	e := &studio{shared: &project.FileSettings{Values: settings}}
	for i := range 2 {
		d := null.New(null.Config{})
		defer d.Close()
		r, err := render.New(d, render.Config{ShadowSize: 64, ProbeSize: 16, RetainGISources: true})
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
		if gi := r.DynamicGI(); !gi.Enabled || gi.ProbeBudget != 16 {
			t.Fatalf("renderer %d did not receive GI settings: %+v", i, gi)
		}
	}
	if err := e.bindGraphics(nil); err != nil || e.graphics != nil {
		t.Fatal("stale renderer after loss", err)
	}
}

func TestGlobalIlluminationSettingsApplyToViewportAndPlayer(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.PlayerPages()
	var live graphicsState
	e.graphics = &live
	open := func() {
		t.Helper()
		click("project")
		click("settings/settings")
		click("project/modules")
		click("project/choose/Global illumination")
	}
	choose := func(field, value string) {
		t.Helper()
		click("project/module/render.gi/" + field + "/choose")
		click("project/choose/" + value)
	}
	open()
	choose("enabled", "On")
	choose("quality", "High")
	choose("bounces", "4")
	choose("rays", "32")
	choose("probe_budget", "8")
	choose("specular", "On")
	if live.gi.Enabled {
		t.Fatal("draft changed viewport")
	}
	click("project/apply")
	want := render.GIConfig{Enabled: true, Quality: "high", Bounces: 4, Rays: 32, ProbeBudget: 8, Specular: true}
	check := func(want render.GIConfig) {
		t.Helper()
		f, err := project.ReadSettings(e.root)
		if err != nil {
			t.Fatal(err)
		}
		_, r, err := launch.Config(f.Values)
		if err != nil || live.gi != want || r.DynamicGI != want {
			t.Fatal(live.gi, r.DynamicGI, err)
		}
	}
	check(want)
	open()
	choose("enabled", "Off")
	click("project/apply")
	check(render.GIConfig{})
	open()
	choose("enabled", "On")
	click("project/apply")
	check(want)
}

func TestLocalLightSettingsForPlayer(t *testing.T) {
	e, click := projectPanel(t)
	e.modules = launch.PlayerPages()
	var live graphicsState
	e.graphics = &live
	click("project")
	click("settings/settings")
	click("project/modules")
	click("project/choose/GPU pipeline · 1")
	click("project/module/render.pipeline/local_lights/choose")
	click("project/choose/1024")
	click("project/module/render.pipeline/gpu_clusters/choose")
	click("project/choose/On")
	click("project/modules")
	click("project/choose/GPU pipeline · 2")
	click("project/module/render.pipeline/pixel_lights/choose")
	click("project/choose/16")
	for _, key := range []string{"virtual_shadows", "gpu_instances", "gpu_shadow_culling", "gpu_shadow_invalidation", "redraw_on_change"} {
		click("project/module/render.pipeline/" + key + "/choose")
		click("project/choose/On")
	}
	click("project/modules")
	click("project/choose/GPU pipeline · 3")
	click("project/module/render.pipeline/optical_blend/choose")
	click("project/choose/On")
	click("project/module/render.pipeline/screen_bounce/choose")
	click("project/choose/35")
	for _, key := range []string{"deep_transparency", "transparent_shadows"} {
		click("project/module/render.pipeline/" + key + "/choose")
		click("project/choose/On")
	}
	click("project/apply")
	f, err := project.ReadSettings(e.root)
	if err != nil {
		t.Fatal(err)
	}
	win, cfg, err := launch.Config(f.Values)
	if live.scene != cfg.SceneOptions() || !win.RedrawOnChange || !cfg.AdaptiveInstances {
		t.Fatalf("viewport=%+v player=%+v on demand=%t", live.scene, cfg.SceneOptions(), win.RedrawOnChange)
	}
	if live.scene.ScreenBounce != .35 || !live.scene.DeepTransparency || !cfg.TransparentShadows {
		t.Fatalf("lighting controls lost: %+v, transparent shadows %t", live.scene, cfg.TransparentShadows)
	}
	if err != nil || cfg.LocalLights != 1024 || cfg.PixelLights != 16 || !cfg.OrderIndependentTransparency || !cfg.VirtualSunShadows || !cfg.GPUClusters || !cfg.VirtualShadows || !cfg.GPUInstances || !cfg.GPUShadowCulling || !cfg.GPUShadowInvalidation || !cfg.RedrawOnChange {
		t.Fatal(cfg.LocalLights, cfg.GPUClusters, cfg.VirtualShadows, err)
	}
}
