package standalone

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

func TestAgentPlaytestCommand(t *testing.T) {
	t.Setenv("PATH", "")
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Test", "lift"); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (studio.AgentReport, error) {
		t.Helper()
		var opt playtestFlags
		var cfg studio.Config
		fs := flag.NewFlagSet("studio", flag.ContinueOnError)
		opt.register(fs)
		fs.StringVar(&cfg.Project, "project", root, "")
		fs.StringVar(&cfg.Scenes, "scene", "scenes/marker.scene", "")
		fs.Bool("update", false, "")
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		if !opt.specified(fs) {
			t.Fatal("must stay headless", args)
		}
		var out bytes.Buffer
		err := opt.run(t.Context(), &out, cfg, fs)
		var r studio.AgentReport
		if out.Len() != 0 {
			if err := json.Unmarshal(out.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
		}
		return r, err
	}
	r, err := run("-playtest", "3d", "-playtest-ticks", "100")
	if err != nil || r.Ticks != 100 || r.Scene != project.FirstScene || r.Failures != 0 || r.Findings == nil {
		t.Fatal(r, err)
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	writePlan := func(plan string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(plan), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writePlan(`{"steps":[{"action":"idle","ticks":15,"expect":"running"}]}`)
	r, err = run("-playtest", "3d", "-playtest-scenario", path)
	if err != nil || r.Ticks != 15 || len(r.Observations) != 1 || !r.Observations[0].Passed || len(r.Seeds) != 0 {
		t.Fatal(r, err)
	}
	for _, args := range [][]string{
		{"-playtest-scenario", path}, {"-playtest", "3d", "-playtest-scenario="},
		{"-playtest", "3d", "-playtest-scenario", path, "-playtest-ticks", "10"},
		{"-mcp", "3d", "-playtest-scenario", path}, {"-regressions", "-playtest-scenario", path},
	} {
		if r, err := run(args...); err == nil || r.Ticks != 0 {
			t.Fatal(args, r, err)
		}
	}
	for _, bad := range []string{
		`{"steps":[{"action":"idle","ticks":1,"expec":"running"}]}`,
		`{"steps":[{"action":"idle","ticks":1}],"repeat":0}`,
		`{"steps":[{"action":"idle","ticks":1}]}{}`,
	} {
		writePlan(bad)
		if r, err := run("-playtest", "3d", "-playtest-scenario", path); err == nil || r.Ticks != 0 {
			t.Fatal(bad, r, err)
		}
	}
	writePlan(`{"steps":[{"action":"idle","ticks":1800,"expect":"running"}],"repeat":3}`)
	const late = "var count=0\nfunc update(){count+=1\nif count==3701 { y=1/0 }}"
	if err := os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte(late), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = run("-playtest", "3d", "-playtest-scenario", path)
	if err == nil || r.Ticks != 3701 || len(r.Observations) != 2 || r.Failures != 1 || len(r.Findings) != 1 {
		t.Fatal(r, err)
	}
	f := r.Findings[0]
	if f.Unstable || f.Step != 3 || f.Tick != 3701 || f.Source == nil || f.Source.File != "scripts/lift.tmod" || f.Source.Line != 3 || len(f.Inputs) != 3 || f.Inputs[2].Ticks != 101 {
		t.Fatal(f)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte("func update(){x=1/0}"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = run("-playtest", "3d", "-scene", project.FirstScene)
	if err == nil || r.Failures != 1 || len(r.Findings) != 1 || r.Findings[0].Severity != "failure" || r.Findings[0].Tick != 1 {
		t.Fatal(r, err)
	}
	r, err = run("-playtest", "2d", "-scene", "missing.scene")
	if err == nil || r.Error == "" || r.Ticks != 0 {
		t.Fatal(r, err)
	}
	for _, args := range [][]string{{"-mcp", "bad"}, {"-mcp", "2d", "-playtest", "3d"}, {"-mcp", "3d", "-playtest-ticks", "20"}, {"-playtest-ticks", "1"}, {"-playtest="}, {"-playtest", "3d", "-update"}, {"-playtest", "2d", "-scene", "a.scene,b.scene"}} {
		if r, err := run(args...); err == nil || r.Ticks != 0 {
			t.Fatal(args, r, err)
		}
	}
}
