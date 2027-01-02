package launch_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
)

func TestReportMatchesHostAndOmitsUnknownPayloads(t *testing.T) {
	f, err := project.ReadProfile("../../../examples/module-settings", "Compact")
	if err != nil {
		t.Fatal(err)
	}
	s := f.Values
	s.Name = "private title"
	s.Rendering.BudgetMB = 24
	s.Platforms = map[string]module.Values{"linux": {
		"render.memory": json.RawMessage(`{"frames":3,"extra":"/home/private"}`),
		"extra.plugin":  json.RawMessage(`{"password":"secret"}`),
		"/local/path":   json.RawMessage(`"private data"`),
	}}
	var args launch.Overrides
	for _, arg := range []string{"render.memory/ceiling_mib=32", "render.pipeline/prewarm=false"} {
		if err := args.Set(arg); err != nil {
			t.Fatal(err)
		}
	}
	for _, arg := range []string{"bad", "bad/key=1", "render.memory/frames=5", "render.pipeline/prewarm=0", "render.memory/ceiling_mib=secret"} {
		if err := args.Set(arg); err == nil {
			t.Fatal(arg)
		}
	}
	r, err := launch.ReportFor(s, "linux", args.Values)
	if err != nil {
		t.Fatal(err)
	}
	_, host, err := launch.ConfigFor(s, "linux", args.Values)
	if err != nil || host.VRAMBudget != 24<<20 || r.Budget != host.VRAMBudget || r.Fields["render.memory/frames"].Source != "linux" || r.Fields["render.memory/frames"].Value != int(host.FramesInFlight) || !host.NoBackgroundPrewarm || r.Fields["render.pipeline/prewarm"].Value != false || r.Fields["render.memory/ceiling_mib"].Source != "Launch" {
		t.Fatal(err, r, host)
	}
	if !slices.Equal(r.Unsupported, []string{"<invalid>", "extra.plugin", "render.memory/extra"}) {
		t.Fatal(r.Unsupported)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), "secret") || strings.Contains(string(data), "/local/path") {
		t.Fatal(err, string(data))
	}
	r, err = launch.ReportFor(s, "windows", nil)
	if err != nil || r.Budget != 16<<20 || r.Fields["render.memory/ceiling_mib"].Source != "Profile Compact" || r.Unsupported == nil || len(r.Unsupported) != 0 {
		t.Fatal(r, err)
	}
	if _, err := launch.ReportFor(s, "/tmp", nil); err == nil {
		t.Fatal("accepted a path")
	}
}

func TestRendererModes(t *testing.T) {
	for _, mode := range []string{"spatial", "quality", "taa", "taa4x"} {
		s := project.DefaultSettings()
		s.Rendering.AntiAliasing = mode
		_, cfg, err := launch.Config(s)
		if err != nil || string(cfg.AntiAliasing) != mode {
			t.Fatal(mode, cfg, err)
		}
	}
}
