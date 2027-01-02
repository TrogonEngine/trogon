package main

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/internal/rulechange"
)

func TestProposeAndSimulate(t *testing.T) {
	before, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "lift.scene")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	exec := func(command, input string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(append(strings.Fields(command), path), strings.NewReader(input), &out); err != nil {
			t.Fatal(command, err)
		}
		return out.String()
	}
	const rule = "when flag then approach y 2.4 by 0.05 else approach y 0.1 by 0.025"
	const propose = "propose -entity Lift -line 2"
	dry := exec(propose, rule+"\r\n")
	file := path + rulechange.Suffix
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a file")
	}
	var p rulechange.Proposal
	if err := json.Unmarshal([]byte(dry), &p); err != nil || len(p) != 1 || len(p[0].Before) != 2 || len(p[0].After) != 2 || p[0].After[0] != p[0].Before[0] || p[0].After[1] != rule {
		t.Fatal(dry, err)
	}
	if got := exec("propose -entity "+p[0].Entity+" -stage", strings.Join(p[0].After, "\n")); got != dry {
		t.Fatal("unexpected full-program proposal", got)
	}
	for command, want := range map[string]string{
		"check -proposal":                          rule,
		"graph -proposal":                          "approach y 2.4 by 0.05",
		"run -ticks 65 -interact Switch":           `"position":[0.45,1.6,0]`,
		"run -proposal -ticks 60 -interact Switch": `"position":[0.45,2.4,0]`,
	} {
		if got := exec(command, ""); !strings.Contains(got, want) {
			t.Errorf("%s: %s", command, got)
		}
	}
	for _, tc := range []struct{ command, input string }{
		{propose, ""}, {propose, "bad rule"}, {propose, "toggle\ntoggle"}, {propose, p[0].Before[1]},
		{propose, "light 7"}, {"propose -entity Missing", "toggle"}, {"propose -entity Lift -line 3", "toggle"},
	} {
		var out bytes.Buffer
		err := run(append(strings.Fields(tc.command), "-stage", path), strings.NewReader(tc.input), &out)
		if err == nil || out.Len() != 0 {
			t.Errorf("accepted %s %q", tc.command, tc.input)
		}
	}
	for name, want := range map[string]string{path: string(before), file: dry} {
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Fatal("file unexpectedly changed", name, err)
		}
	}
	for _, bad := range []string{
		strings.Replace(dry, "1.6", "1.9", 1),
		strings.Replace(dry, `"before":`, `"extra":0,"before":`, 1),
		strings.Replace(dry, `"before":`, `"before":[],"before":`, 1),
		strings.Replace(dry, p[0].Entity, "not-an-id", 1),
		strings.Replace(dry, rule, p[0].Before[1], 1),
		strings.Repeat(" ", 128<<10) + dry,
	} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := run([]string{"check", "-proposal", path}, nil, &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid or stale proposal", out.String())
		}
	}
}

func TestAgentBatchChangesAndTrace(t *testing.T) {
	scene, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile("../../examples/signals/channel-2.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "lift.scene")
	if err := os.WriteFile(path, scene, 0600); err != nil {
		t.Fatal(err)
	}
	exec := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(append(args, path), bytes.NewReader(input), &out); err != nil {
			t.Fatal(args, err)
		}
		return out.String()
	}
	dry := exec("propose", "-batch")
	if staged := exec("propose", "-batch", "-stage"); staged != dry {
		t.Fatal("stage diverged", staged)
	}
	var report report
	if err := json.Unmarshal([]byte(exec("check", "-proposal")), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Channels) != 1 || report.Channels[0].Channel != 2 || len(report.Channels[0].Senders) != 1 || len(report.Channels[0].Receivers) != 2 || len(report.Warnings) != 0 {
		t.Fatal("wrong connections", report)
	}
	if s := exec("graph", "-proposal"); strings.Contains(s, "C1((") || strings.Count(s, "C2 -. next tick") != 2 {
		t.Fatal("wrong channel in diagram", s)
	}
	for _, tc := range []struct {
		ticks                  string
		sent, queued, received int
	}{
		{"1", 1, 2, 0}, {"2", 0, 0, 2}, {"3", 0, 0, 0},
	} {
		s := exec("run", "-proposal", "-interact", "Switch", "-trace", "-ticks", tc.ticks)
		if strings.Count(s, `"sent":[2]`) != tc.sent || strings.Count(s, `"pending":[2]`) != tc.queued || strings.Count(s, `"received":[2]`) != tc.received || strings.Count(s, `"visited":[1,2,3,4]`) != tc.received {
			t.Fatal("wrong trace", s)
		}
	}
	if s := exec("run", "-proposal", "-interact", "Switch", "-ticks", "60"); !strings.Contains(s, `"position":[0.45,2.4,0]`) || !strings.Contains(s, `"intensity":2`) || strings.Contains(s, `"trace"`) {
		t.Fatal("unexpected simulation output", s)
	}
	if s := exec("check"); !strings.Contains(s, `"channel":1`) {
		t.Fatal("modified original", s)
	}
	for _, bad := range []string{
		`[]`, `null`, `[{"entity":"Lamp","rules":[]}]`,
		`[{"entity":"Lift","line":1,"rules":["toggle","send 4"]}]`,
		`[{"entity":"Lamp","rules":["toggle"],"unexpected":true}]`,
		strings.Replace(string(input), "Lamp", report.Channels[0].Senders[0], 1),
		strings.Replace(string(input), "Lamp", "missing", 1),
		strings.Replace(string(input), "light 2", "invalid", 1),
	} {
		var out bytes.Buffer
		if err := run([]string{"propose", "-batch", "-stage", path}, strings.NewReader(bad), &out); err == nil || out.Len() != 0 {
			t.Fatal("bad batch accepted", bad, out.String())
		}
	}
	if b, err := os.ReadFile(path + rulechange.Suffix); err != nil || string(b) != dry {
		t.Fatal("invalid batch replaced valid proposal", err)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, scene) {
		t.Fatal("edited scene", err)
	}
}
