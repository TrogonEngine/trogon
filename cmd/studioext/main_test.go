package main

import (
	"bytes"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

func TestExtensionDistribution(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "workshop")
	exe := filepath.Join(root, "custom-studio")
	var out bytes.Buffer
	call := func(args ...string) {
		t.Helper()
		if err := run(t.Context(), args, &out); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
	}
	call("new", dir, "github.com/example/workshop")
	if run(t.Context(), []string{"new", dir, "github.com/example/replacement"}, &out) == nil {
		t.Fatal("overwrote existing module")
	}
	if testing.Short() {
		return
	}
	t.Setenv("GOPROXY", "off")
	call("test", dir)
	call("install", exe, dir)
	if info, err := os.Stat(exe); err != nil || info.Size() == 0 {
		t.Fatal("missing custom Studio", err)
	}
	info, err := buildinfo.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	var development bool
	for _, setting := range info.Settings {
		if setting.Key == "-tags" && setting.Value == "agentapi" {
			development = true
		}
	}
	if development != attach.Enabled {
		t.Fatal("changed Studio development mode", info.Settings)
	}
	data, err := exec.CommandContext(t.Context(), exe, "-extension-report").Output()
	if err != nil {
		t.Fatal(err)
	}
	var linked []studioext.Source
	if err := json.Unmarshal(data, &linked); err != nil || len(linked) != 1 || linked[0].Module != "github.com/example/workshop" || linked[0].Dir != dir {
		t.Fatal(string(data), err)
	}
	if err := run(t.Context(), []string{"install", exe, dir}, &out); err == nil {
		t.Fatal("overwrote existing binary")
	}
}
