package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/editor/project"
	"github.com/trogonengine/trogon/editor/studio"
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
