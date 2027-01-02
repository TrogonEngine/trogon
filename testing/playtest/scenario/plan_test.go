package scenario

import (
	"encoding/json"
	"math"
	"testing"
)

func TestExpandBoundaries(t *testing.T) {
	for _, p := range []Plan{
		{Repeat: 0, Steps: []Step{{Action: "idle", Ticks: 1}}},
		{Repeat: math.MaxInt, Steps: []Step{{Action: "idle", Ticks: 1}}},
		{Repeat: 1, Steps: []Step{{Action: "idle", Ticks: math.MaxInt}}},
		{Repeat: 3, Steps: []Step{{Action: "idle", Ticks: MaxTicks/3 + 1}}},
		{Repeat: 1, Steps: []Step{{Action: "idle", Ticks: 1}}, Trace: []byte{0}},
		{Repeat: 1, Steps: []Step{{Action: "idle", Ticks: 1}}, Budget: Budget{FrameMS: -1}},
	} {
		if _, err := p.Expand(); err == nil {
			t.Fatalf("accepted %+v", p)
		}
	}
	p := Plan{Repeat: MaxSteps, Steps: []Step{{Action: "idle", Ticks: 3}}}
	got, err := p.Expand()
	if err != nil || len(got.Steps) != MaxSteps || got.Repeat != 1 {
		t.Fatal(err)
	}
	p.Steps[0].Action = "right"
	if got.Steps[0].Action != "idle" {
		t.Fatal("expanded steps share storage")
	}
}

func TestStateChecks(t *testing.T) {
	var state any
	if err := json.Unmarshal([]byte(`{"inventory":{"keys/a":[1,3]},"health":12,"quest":{"active":true}}`), &state); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path, op, expected string
		pass               bool
	}{
		{"/inventory/keys~1a/1", "eq", "3", true},
		{"/health", "ge", "10", true},
		{"/health", "lt", "10", false},
		{"/quest/active", "eq", "true", true},
		{"/quest/unknown", "ne", "true", false},
		{"/inventory/keys~1a/99", "gt", "0", false},
	} {
		p := Predicate{At: test.path, Op: test.op, Value: json.RawMessage(test.expected)}
		cond, err := Compile(&p)
		if err != nil || cond.Holds(state) != test.pass {
			t.Fatal(test, err)
		}
		if !test.pass && cond.Unmet() == "" {
			t.Fatal("missing diagnostic")
		}
	}
	for _, pred := range []Predicate{{At: "health", Op: "eq", Value: json.RawMessage("12")}, {At: "/health", Op: "lt", Value: json.RawMessage("true")}, {At: "/health", Op: "delete", Value: json.RawMessage("2")}} {
		if _, err := Compile(&pred); err == nil {
			t.Fatal(pred)
		}
	}
	p := Plan{Checks: map[string]Predicate{"safe": {At: "/health", Op: "ge", Value: json.RawMessage("10")}}}
	if _, err := p.Conditions(); err == nil {
		t.Fatal("overrode built-in check")
	}
}
