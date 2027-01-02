package launch_test

import (
	"encoding/json"
	"flag"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
)

func TestPlayerFlags(t *testing.T) {
	parse := func(args ...string) launch.PlayerFlags {
		t.Helper()
		var f launch.PlayerFlags
		fs := flag.NewFlagSet("report", flag.ContinueOnError)
		f.Register(fs)
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		return f
	}
	s := project.DefaultSettings()
	if parse().Specified() {
		t.Fatal("registration enabled player overrides")
	}
	for _, f := range []launch.PlayerFlags{
		parse("-device-kind", "desktop"),
		parse("-vram-mib", "512"),
		parse("-device-profiles", filepath.Join(t.TempDir(), "missing.json")),
	} {
		if _, _, err := f.Resolve(s, "linux"); err == nil || !f.Specified() {
			t.Fatalf("expected invalid device options to be detected: %+v", f)
		}
	}
	f := parse("-set", "render.memory/ceiling_mib=32", "-set", "render.pipeline/prewarm=false")
	cfg, actual, err := f.Resolve(s, "linux")
	if err != nil || !f.Specified() || !cfg.NoBackgroundPrewarm || cfg.VRAMBudget != 32<<20 {
		t.Fatal(actual, err)
	}
	expected, err := launch.ReportFor(s, "linux", f.Overrides.Values)
	if err != nil {
		t.Fatal(err)
	}
	a, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(expected)
	if err != nil || string(a) != string(b) {
		t.Fatalf("report changed without a device catalog: %s vs %s, err=%v", a, b, err)
	}
}
