package launch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

func TestRendererLayers(t *testing.T) {
	root := t.TempDir()
	f, err := project.ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Values
	pages := launch.RendererPages()
	for _, p := range pages {
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
	}
	s.Modules = module.Values{
		"render.memory":   json.RawMessage(`{"ceiling_mib":128,"frames":3,"deferred_mib":64,"bucket_px":16,"unknown":[{"future":1234567890123456789}]}`),
		"render.pipeline": json.RawMessage(`{"probe_px":128,"variants":64,"prewarm":false,"occlusion":false}`),
	}
	profile := s.Snapshot()
	profile.Modules = module.Values{"render.memory": json.RawMessage(`{"ceiling_mib":64}`)}
	s.Profiles = map[string]project.Profile{"Small": profile}
	s.Platforms = map[string]module.Values{"linux": {"render.memory": json.RawMessage(`{"ceiling_mib":32}`)}}
	if err := f.Save(s); err != nil {
		t.Fatal(err)
	}
	f, err = project.ReadProfile(root, "Small")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, project.SettingsFile)
	before, _ := os.ReadFile(path)
	for _, tc := range []struct {
		target    string
		transient module.Values
		want      uint64
	}{
		{"windows", nil, 64}, {"linux", nil, 32}, {"linux", module.Values{"render.memory": json.RawMessage(`{"ceiling_mib":16}`)}, 16},
	} {
		_, r, err := launch.ConfigFor(f.Values, tc.target, tc.transient)
		if err != nil || r.VRAMBudget != tc.want<<20 || r.DeferredBytes != 64<<20 || r.FramesInFlight != 3 || r.TargetBucket != 16 || r.ProbeSize != 128 || r.MaxVariants != 64 || !r.NoOcclusionCulling || !r.NoBackgroundPrewarm {
			t.Fatal(r, err)
		}
	}
	s.Rendering.BudgetMB = 8
	if _, r, err := launch.ConfigFor(s, "linux", nil); err != nil || r.VRAMBudget != 8<<20 {
		t.Fatal("ceiling raised budget", r, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("launch changed project")
	}
	if err := pages[0].Set(&f.Values.Modules, "ceiling_mib", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(f.Values); err != nil {
		t.Fatal(err)
	}
	f, err = project.ReadProfile(root, "Small")
	if err != nil {
		t.Fatal(err)
	}
	if _, r, err := launch.ConfigFor(f.Values, "windows", nil); err != nil || r.VRAMBudget != 128<<20 {
		t.Fatal("reset did not restore project", r, err)
	}
}

func TestLocalLightsPlayerLaunch(t *testing.T) {
	const key = "render.pipeline/local_lights"
	s := project.DefaultSettings()
	var flags launch.PlayerFlags
	check := func(target string, want int, source string, gpu bool) {
		t.Helper()
		cfg, report, err := flags.Resolve(s, target)
		if err != nil {
			t.Fatal(err)
		}
		field := report.Fields[key]
		if cfg.LocalLights != want || cfg.GPUClusters != gpu || field.Value != want || field.Source != source || !field.Enabled {
			t.Fatalf("%s: lights=%d GPU=%v report=%+v, want %d from %s GPU=%v", target, cfg.LocalLights, cfg.GPUClusters, field, want, source, gpu)
		}
	}
	check("windows", 0, "Default", false)
	s.Modules = module.Values{"render.pipeline": json.RawMessage(`{"local_lights":512}`)}
	s.Platforms = map[string]module.Values{"linux": {"render.pipeline": json.RawMessage(`{"local_lights":1024,"gpu_clusters":true}`)}}
	check("windows", 512, "Project", false)
	check("linux", 1024, "linux", true)
	if err := flags.Overrides.Set(key + "=256"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"-1", "300", "2048", "true"} {
		if err := flags.Overrides.Set(key + "=" + bad); err == nil {
			t.Fatal("accepted invalid local lights override", bad)
		}
	}
	check("linux", 256, "Launch", true)
	if err := flags.Overrides.Set(key + "=0"); err != nil {
		t.Fatal(err)
	}
	check("linux", 0, "Launch", true)
	s.Modules["render.pipeline"] = json.RawMessage(`{"local_lights":768}`)
	if _, _, err := launch.Config(s); err == nil {
		t.Fatal("accepted unsupported local light budget")
	}
}

func TestGPUClustersPlayerLaunch(t *testing.T) {
	const key = "render.pipeline/gpu_clusters"
	s := project.DefaultSettings()
	s.Platforms = map[string]module.Values{"linux": {"render.pipeline": json.RawMessage(`{"gpu_clusters":true}`)}}
	var flags launch.PlayerFlags
	check := func(target string, want bool) {
		t.Helper()
		cfg, report, err := flags.Resolve(s, target)
		if err != nil {
			t.Fatal(err)
		}
		if field := report.Fields[key]; field.Value != want || cfg.GPUClusters != want {
			t.Fatalf("%s: GPUClusters=%v, report=%+v, want %v", target, cfg.GPUClusters, field, want)
		}
	}
	check("windows", false)
	check("linux", true)
	if err := flags.Overrides.Set(key + "=false"); err != nil {
		t.Fatal(err)
	}
	check("linux", false)
	if err := flags.Overrides.Set(key + "=1"); err == nil {
		t.Fatal("accepted a non-boolean GPU clustering override")
	}
}

func TestVirtualShadowsPlayerLaunch(t *testing.T) {
	const key = "render.pipeline/virtual_shadows"
	s := project.DefaultSettings()
	var flags launch.PlayerFlags
	check := func(target string, want bool, source string) {
		t.Helper()
		cfg, report, err := flags.Resolve(s, target)
		if err != nil {
			t.Fatal(err)
		}
		field := report.Fields[key]
		if cfg.VirtualShadows != want || field.Value != want || field.Source != source || !field.Enabled {
			t.Fatalf("%s: virtual shadows=%v report=%+v, want %v from %s", target, cfg.VirtualShadows, field, want, source)
		}
	}
	check("linux", false, "Default")
	s.Modules = module.Values{"render.pipeline": json.RawMessage(`{"virtual_shadows":true}`)}
	s.Platforms = map[string]module.Values{"linux": {"render.pipeline": json.RawMessage(`{"virtual_shadows":false}`)}}
	check("windows", true, "Project")
	check("linux", false, "linux")
	if err := flags.Overrides.Set(key + "=true"); err != nil {
		t.Fatal(err)
	}
	if err := flags.Overrides.Set(key + "=1"); err == nil {
		t.Fatal("accepted a non-boolean virtual shadows override")
	}
	check("linux", true, "Launch")
	s.Modules["render.pipeline"] = json.RawMessage(`{"virtual_shadows":"on"}`)
	if _, _, err := launch.Config(s); err == nil {
		t.Fatal("accepted a non-boolean virtual shadows setting")
	}
}

func TestBadRendererSettings(t *testing.T) {
	s := project.DefaultSettings()
	for _, raw := range []string{`{"ceiling_mib":-1}`, `{"frames":"3"}`, `{"frames":null}`, `{"frames":1.5}`, `{"bucket_px":99999}`, `[]`} {
		s.Modules = module.Values{"render.memory": json.RawMessage(raw)}
		if _, _, err := launch.Config(s); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	s.Modules = nil
	s.Platforms = map[string]module.Values{"../invalid": {}}
	if err := s.Validate(); err == nil {
		t.Fatal("accepted invalid platform")
	}
}

func TestResidentPipelinePlayerLaunch(t *testing.T) {
	s := project.DefaultSettings()
	var flags launch.PlayerFlags
	check := func(target string, instances, casters, pages, redraw bool) {
		t.Helper()
		cfg, _, err := flags.Resolve(s, target)
		if err != nil || cfg.GPUInstances != instances || cfg.GPUShadowCulling != casters || cfg.GPUShadowInvalidation != pages || cfg.RedrawOnChange != redraw || cfg.VirtualShadows {
			t.Fatalf("%s: instances=%t casters=%t pages=%t reuse=%t virtual=%t err=%v", target, cfg.GPUInstances, cfg.GPUShadowCulling, cfg.GPUShadowInvalidation, cfg.RedrawOnChange, cfg.VirtualShadows, err)
		}
	}
	check("linux", false, false, false, true)
	win, renderer, err := launch.Config(s)
	if err != nil || !win.RedrawOnChange || !renderer.RedrawOnChange {
		t.Fatalf("static view reuse defaults: window=%v renderer=%v error=%v", win.RedrawOnChange, renderer.RedrawOnChange, err)
	}
	s.Modules = module.Values{"render.pipeline": json.RawMessage(`{"redraw_on_change":false}`)}
	win, renderer, err = launch.Config(s)
	if err != nil || win.RedrawOnChange || renderer.RedrawOnChange {
		t.Fatalf("explicit continuous drawing: window=%v renderer=%v error=%v", win.RedrawOnChange, renderer.RedrawOnChange, err)
	}
	s.Modules = module.Values{"render.pipeline": json.RawMessage(`{"gpu_instances":true,"gpu_shadow_culling":true,"redraw_on_change":true}`)}
	s.Platforms = map[string]module.Values{"linux": {"render.pipeline": json.RawMessage(`{"gpu_shadow_culling":false,"gpu_shadow_invalidation":true}`)}}
	check("windows", true, true, false, true)
	check("linux", true, true, true, true)
	for _, id := range []string{"gpu_instances", "gpu_shadow_invalidation", "redraw_on_change"} {
		if err := flags.Overrides.Set("render.pipeline/" + id + "=false"); err != nil {
			t.Fatal(err)
		}
	}
	check("linux", false, false, false, false)
}
