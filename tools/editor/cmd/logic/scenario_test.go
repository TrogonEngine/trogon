package main

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
)

func TestAgentScenarioWorkflow(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/signals")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "lift.scene")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(wantError string, args ...string) scenario.Report {
		t.Helper()
		var stdout bytes.Buffer
		err := run(append(append([]string{"test"}, args...), path), nil, &stdout)
		if wantError == "" && err != nil || wantError != "" && (err == nil || !strings.Contains(err.Error(), wantError)) {
			t.Fatalf("expected %q, got %v", wantError, err)
		}
		var r scenario.Report
		if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := exec(""); r.Passed != 10 || r.Failed != 0 || r.Ticks != 128 {
		t.Fatal(r)
	}
	var out bytes.Buffer
	input := strings.NewReader("when flag then approach y 2.4 by 0.05 else approach y 0.1 by 0.025")
	if err := run([]string{"propose", "-entity", "Lift", "-line", "2", "-stage", path}, input, &out); err != nil {
		t.Fatal(err)
	}
	r := exec("tick 2 on Lift.y", "-proposal")
	if r.Failed != 3 || r.Passed != 7 || r.Ticks != 128 || len(r.Checks) != 10 {
		t.Fatal(r)
	}
	first := r.Checks[2]
	if first.OK || first.Operation != 4 || first.Rule != 2 || !strings.Contains(first.Source, "y 2.4") || first.Actual != float64(.15) || first.Expected != float64(.125) {
		t.Fatal(first)
	}
	if r := exec("", "-case", path+".higher.test.json", "-proposal"); r.Passed != 11 || r.Failed != 0 || r.Ticks != 160 {
		t.Fatal(r)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(original, data) {
		t.Fatal("scenario changed the scene", err)
	}
	out.Reset()
	if err := run([]string{"test", "-case", path + scenario.Suffix, "-"}, bytes.NewReader(original), &out); err != nil || !strings.Contains(out.String(), `"passed":10`) {
		t.Fatal(err, out.String())
	}
}
