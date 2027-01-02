package launch_test

import (
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestGraphicsFeatureLayers(t *testing.T) {
	s := project.DefaultSettings()
	check := func(platform string, overrides module.Values, want [3]bool) {
		t.Helper()
		_, cfg, err := launch.ConfigFor(s, platform, overrides)
		got := [3]bool{cfg.HardwareRayQueries, cfg.GeometryStreaming, cfg.VirtualTextures}
		if err != nil || got != want || (cfg.Preset == "Default") != want[0] {
			t.Fatal(platform, got, want, err)
		}
	}
	check("linux", nil, [3]bool{})
	s.Modules = module.Values{"render.features": json.RawMessage(`{"hardware_ray_queries":true,"geometry_streaming":true}`)}
	s.Platforms = map[string]module.Values{"linux": {"render.features": json.RawMessage(`{"geometry_streaming":false,"virtual_textures":true}`)}}
	check("windows", nil, [3]bool{true, true, false})
	check("linux", nil, [3]bool{true, false, true})
	check("linux", module.Values{"render.features": json.RawMessage(`{"hardware_ray_queries":false}`)}, [3]bool{false, false, true})
}

func TestGlobalIlluminationLayers(t *testing.T) {
	s := project.DefaultSettings()
	_, r, err := launch.ConfigFor(s, "linux", nil)
	if err != nil || r.DynamicGI != (render.GIConfig{}) {
		t.Fatal("GI should be opt-in", r.DynamicGI, err)
	}
	s.Modules = module.Values{"render.gi": json.RawMessage(`{"enabled":true}`)}
	_, r, err = launch.ConfigFor(s, "linux", nil)
	if err != nil || r.DynamicGI != (render.GIConfig{Enabled: true, Quality: "medium", Bounces: 3, Rays: 64, ProbeBudget: 32}) {
		t.Fatal("defaults", r.DynamicGI, err)
	}
	s.Platforms = map[string]module.Values{"linux": {"render.gi": json.RawMessage(`{"quality":"low","rays":16,"probe_budget":1,"specular":true}`)}}
	data := []byte(`{"fallback":"small","profiles":[{"name":"small","modules":{"render.gi":{"rays":32,"bounces":2}}}]}`)
	var flags launch.Overrides
	for _, opt := range []string{"render.gi/bounces=8", "render.gi/probe_budget=4096"} {
		if err := flags.Set(opt); err != nil {
			t.Fatal(err)
		}
	}
	_, r, report, err := launch.DeviceConfigFor(s, "linux", flags.Values, data, launch.Device{})
	if err != nil || r.DynamicGI != (render.GIConfig{Enabled: true, Quality: "low", Bounces: 8, Rays: 32, ProbeBudget: 4096, Specular: true}) {
		t.Fatal("resolved", r.DynamicGI, err)
	}
	for field, source := range map[string]string{"enabled": "Project", "quality": "linux", "rays": "Device small", "bounces": "Launch", "probe_budget": "Launch", "specular": "linux"} {
		v := report.Fields["render.gi/"+field]
		if !v.Enabled || v.Source != source {
			t.Fatal(field, v)
		}
	}
	if err := flags.Set("render.gi/enabled=false"); err != nil {
		t.Fatal(err)
	}
	_, r, report, err = launch.DeviceConfigFor(s, "linux", flags.Values, data, launch.Device{})
	v := report.Fields["render.gi/rays"]
	if err != nil || r.DynamicGI != (render.GIConfig{}) || v.Enabled || v.Value != 32 || v.Source != "Device small" {
		t.Fatal("disabled GI lost settings or remained active", r.DynamicGI, v, err)
	}
}

func TestRejectInvalidGlobalIllumination(t *testing.T) {
	s := project.DefaultSettings()
	for _, raw := range []string{`{"enabled":1}`, `{"quality":"ultra"}`, `{"bounces":0}`, `{"bounces":9}`, `{"rays":4}`, `{"rays":8192}`, `{"probe_budget":0}`, `{"probe_budget":4097}`, `{"specular":"on"}`} {
		s.Modules = module.Values{"render.gi": json.RawMessage(raw)}
		if _, _, err := launch.Config(s); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}
