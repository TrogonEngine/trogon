package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestGoCommands(t *testing.T) {
	const dir = "../../examples/golift"
	for _, tc := range []struct {
		args  []string
		want  string
		fails bool
	}{
		{[]string{"check", "-code", dir}, "6 entities  ·  3 graphs  ·  2 tests", false},
		{[]string{"graph", "-code", dir}, "flowchart TD\n", false},
		{[]string{"test", "-code", dir}, "11 passed, 0 failed in 160 ticks", false},
		{[]string{"test", "-code", "-case", "Direct signal", dir}, "5 passed, 0 failed in 2 ticks", false},
		{[]string{"test", "-code", "-case", "Missing", dir}, "no test named", true},
		{[]string{"graph", "-code", "-proposal", dir}, "usage:", true},
		{[]string{"test", "-code", "-"}, "usage:", true},
	} {
		var out bytes.Buffer
		err := run(tc.args, strings.NewReader(""), &out)
		if (err != nil) != tc.fails {
			t.Fatal(tc.args, err)
		}
		if err != nil {
			out.WriteString(err.Error())
		}
		if !strings.Contains(out.String(), tc.want) || len(tc.args) == 5 && strings.Contains(out.String(), "Round trip") {
			t.Fatal(tc.args, out.String())
		}
	}
}

func TestGoReplayCommands(t *testing.T) {
	exec := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(append(args, "../../examples/golift"), strings.NewReader(""), &out); err != nil {
			t.Fatal(args, err)
		}
		return out.String()
	}
	contains := func(out string, want ...string) {
		t.Helper()
		for _, part := range want {
			if !strings.Contains(out, part) {
				t.Fatalf("missing %q in %s", part, out)
			}
		}
	}
	trace := exec("run", "-code", "-trace", "-interact", "Switch", "-ticks", "2")
	contains(trace, "Tick 1\n", "code.Interact() = true  lift.go:", "sent=[2]", "pending=[2]", "Tick 2\n", "position=[0.45 0.15 0]", "received=[2]", "code.Signal(2) = true", "4  code.Approach(code.Y, 2.4, 0.05)  lift.go:", "intensity=2")
	if trace != exec("run", "-code", "-trace", "-case", "Round trip", "-ticks", "2") {
		t.Fatal("Go case diverged from manual input")
	}
	window := exec("run", "-code", "-trace", "-case", "Round trip", "-ticks", "67", "-from", "65", "-entity", "Lift")
	contains(window, "Tick 65\n", "pending=[2]", "Tick 66\n", "received=[2]", "code.Flag() = false", "Tick 67\n", "code.Approach(code.Y, 0.1, 0.025)")
	if strings.Count(window, "Tick ") != 3 || strings.Contains(window, "Lamp") || strings.Contains(window, "Switch") {
		t.Fatal(window)
	}
	final := exec("run", "-code", "-case", "Round trip")
	contains(final, "Tick 160\n", "Lift  flag=false  position=[0.45 0.1 0]", "intensity=7")
	if strings.Contains(final, "code.") || strings.Count(final, "Tick ") != 1 {
		t.Fatal(final)
	}
	direct := exec("run", "-code", "-signal", "Lift:2")
	contains(direct, "Lift  flag=true", "received=[2]", "Lamp  flag=false", "intensity=7")
	graph := exec("graph", "-code", "-ticks", "2", "-interact", "Switch")
	contains(graph, "%% Tick 2", "flowchart TD", "C2 ==>|received| G1N1", "G1N3 ==>|yes| G1N4", "G1N4[\"approach y 2.4 by 0.05\"]:::visited")
	if strings.Contains(graph, "==>|sent|") || strings.Contains(exec("graph", "-code"), ":::visited") {
		t.Fatal("spurious highlight")
	}
}

func TestGoReplayErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "-code", "-from", "2"}, "requires -trace"},
		{[]string{"run", "-code", "-trace", "-from", "4", "-ticks", "3"}, "-from must"},
		{[]string{"run", "-code", "-signal", "Lift:0"}, "CHANNEL"},
		{[]string{"run", "-code", "-signal", "Lift"}, "CHANNEL"},
		{[]string{"run", "-code", "-entity", "Nonexistent"}, "unknown graph"},
		{[]string{"graph", "-code", "-ticks", "100001"}, "ticks must"},
		{[]string{"graph", "-code", "-interact", "Switch", "-case", "Round trip"}, "choose one"},
		{[]string{"graph", "-code", "-case", "No test"}, "no test named"},
		{[]string{"graph", "-code", "-interact", "Base"}, "unknown graph"},
		{[]string{"graph", "-ticks", "1"}, "usage:"},
		{[]string{"run", "-signal", "Lamp:2"}, "usage:"},
	} {
		var out bytes.Buffer
		err := run(append(tc.args, "../../examples/golift"), strings.NewReader(""), &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
			t.Fatal(tc.args, err, out.String())
		}
	}
}
