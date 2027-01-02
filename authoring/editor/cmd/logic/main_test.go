package main

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"strings"
	"testing"
)

const example = "../../examples/signals/lift.scene"

func TestAgentWorkflow(t *testing.T) {
	before, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(args, bytes.NewReader(before), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	var summary report
	if err := json.Unmarshal([]byte(exec("check", example)), &summary); err != nil {
		t.Fatal(err)
	}
	if len(summary.Graphs) != 3 || len(summary.Warnings) != 0 || summary.Graphs[1].Operations != 5 || len(summary.Graphs[1].Rules) != 2 {
		t.Fatal(summary)
	}
	graph := exec("graph", "-")
	if graph != exec("graph", example) {
		t.Fatal("nondeterministic diagram")
	}
	for _, s := range []string{"flowchart TD", "Switch", "Lift", "Lamp", "-->|no|", "G0N2 -.-> C1", "C1 -. next tick .-> G1N1", "C1 -. next tick .-> G2N1"} {
		if !strings.Contains(graph, s) {
			t.Fatalf("missing %q in %s", s, graph)
		}
	}
	for _, test := range []struct{ ticks, want string }{
		{"1", `"pending":[1]`}, {"2", `"position":[0.45,0.125,0]`}, {"65", `"position":[0.45,1.6,0]`},
	} {
		state := exec("run", "-interact", "Switch", "-ticks", test.ticks, example)
		if !strings.Contains(state, test.want) {
			t.Fatal(state)
		}
	}
	after, err := os.ReadFile(example)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("project changed", err)
	}
}

func TestAgentDiagnostics(t *testing.T) {
	src, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ args, old, new, want string }{
		{"check", "then send 1", "then send 0", "rule 1"},
		{"check", "when flag then approach", "when flag then teleport", "rule 2"},
		{"check", "gfx.light", "custom.light", "needs gfx.light"},
		{"run -ticks 0", "", "", "ticks"},
		{"run -interact Missing", "", "", "unknown graph"},
		{"run -interact Lift", "Switch", "Lift", "ambiguous"},
		{"graph", "gameplay.graph", "custom.graph", "no gameplay.graph"},
	} {
		scene := strings.ReplaceAll(string(src), tc.old, tc.new)
		var out bytes.Buffer
		err := run(append(strings.Fields(tc.args), "-"), strings.NewReader(scene), &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
			t.Errorf("%s: expected %s; got %v %s", tc.args, tc.want, err, out.String())
		}
	}
	var out bytes.Buffer
	if err := run([]string{"check", "-"}, strings.NewReader(strings.ReplaceAll(string(src), "send 1", "send 2")), &out); err != nil || !strings.Contains(out.String(), "no receiver") || !strings.Contains(out.String(), "no sender") {
		t.Fatal(err, out.String())
	}
}
