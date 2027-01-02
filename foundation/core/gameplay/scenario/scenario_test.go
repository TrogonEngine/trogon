package scenario_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sandbox(t *testing.T) world.Store {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), gameplay.Plugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	w, err := a.CreateWorld(core.WorldConfig{Name: "test", Mode: core.WorldPlay})
	must(t, err)
	st, _ := world.StoreOf(w)
	return st
}

func spawn(t *testing.T, st world.Store, name string, rules ...string) uuid.UUID {
	t.Helper()
	id := uuid.NewV4()
	obj, err := st.Spawn(id)
	must(t, err)
	_, err = st.Add(obj, world.TransformComponentID)
	must(t, err)
	n, err := st.Add(obj, world.NameComponentID)
	must(t, err)
	n.(*world.Name).Text, err = core.NewText(name)
	must(t, err)
	g, err := st.Add(obj, gameplay.GraphComponentID)
	must(t, err)
	g.(*gameplay.Graph).Nodes, err = gameplay.EncodeRules(rules)
	must(t, err)
	return id
}

func TestTickOrderingAndExactChannelSets(t *testing.T) {
	st := sandbox(t)
	spawn(t, st, "Lamp", "when signal 32 then toggle", "when flag then move x 0.1")
	spawn(t, st, "Switch", "when interact then send 1", "when interact then send 32")
	spec, err := scenario.Read(strings.NewReader(`{
		"name":"test",
		"inputs":[
			{"tick":5,"entity":"Lamp","action":"signal","channel":32},
			{"tick":1,"entity":"Switch","action":"interact"}
		],
		"checks":[
			{"tick":5,"entity":"Lamp","received":[32],"flag":false,"x":0.3},
			{"tick":1,"entity":"Switch","sent":[32,1]},
			{"tick":1,"entity":"Lamp","received":[],"pending":[32],"x":0},
			{"tick":2,"entity":"Lamp","received":[32],"pending":[],"flag":true,"x":0.1}
		]
	}`))
	must(t, err)
	run, err := spec.Start(st)
	must(t, err)
	for !run.Done() {
		must(t, run.Step(st))
	}
	r := run.Report
	if r.Failed != 0 || r.Passed != 11 || r.Ticks != 5 || r.Checks[0].Entity != "Switch" || r.Checks[0].Tick != 1 {
		t.Fatal(r)
	}
	if !slices.Equal(r.Checks[0].Actual.([]int), []int{1, 32}) {
		t.Fatal(r.Checks[0])
	}
	if r.Checks[4].Operation != 4 || r.Checks[4].Rule != 2 || r.Checks[4].Trace.Received != 1<<31 {
		t.Fatal("lost earlier operation path", r.Checks[4])
	}
	if err := run.Step(st); err == nil {
		t.Fatal("extra step")
	}
}

func TestScenarioDiagnosticsBeforeInputs(t *testing.T) {
	st := sandbox(t)
	id := spawn(t, st, "Pad", "when interact then toggle")
	spawn(t, st, "Pad", "toggle")
	obj, _ := st.Lookup(id)
	base := scenario.Scenario{Name: "inputs", Inputs: []scenario.Input{{Tick: 1, Entity: id.String(), Action: "interact"}}}
	check := scenario.Check{Tick: 1, Entity: id.String(), Sent: []int{}}
	for _, bad := range []scenario.Check{
		{Tick: 1, Entity: "Pad", Sent: []int{}},
		{Tick: 1, Entity: "Missing", Sent: []int{}},
		{Tick: 1, Entity: id.String()},
		{Tick: 0, Entity: id.String(), Sent: []int{1}},
		{Tick: scenario.MaxTicks + 1, Entity: id.String(), Pending: []int{1}},
		{Tick: 1, Entity: id.String(), Pending: []int{33}},
		{Tick: 1, Entity: id.String(), Received: []int{2, 2}},
		{Tick: 1, Entity: id.String(), Intensity: new(float32)},
	} {
		base.Checks = []scenario.Check{check, bad}
		if _, err := base.Start(st); err == nil {
			t.Errorf("accepted invalid expectation %+v", bad)
		}
	}
	base.Checks = []scenario.Check{check}
	for _, in := range []scenario.Input{
		{Tick: 1, Entity: id.String(), Action: "signal", Channel: 0},
		{Tick: 1, Entity: id.String(), Action: "interact", Channel: 1},
		{Tick: 2, Entity: id.String(), Action: "interact"},
		{Tick: 1, Entity: id.String(), Action: "unknown"},
	} {
		spec := base
		spec.Inputs = append(spec.Inputs, in)
		if _, err := spec.Start(st); err == nil {
			t.Errorf("accepted invalid input %+v", in)
		}
	}
	if st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph).Pulse {
		t.Fatal("preflight triggered a graph")
	}
	_, err := base.Start(st)
	must(t, err)
}

func TestScenarioRejectsMalformedFiles(t *testing.T) {
	for _, in := range []string{`{"name":"a","name":"b"}`, `{"checks":[{"unknown":1}]}`, `{"name":"x"}{}`, strings.Repeat(" ", scenario.MaxBytes) + "{}"} {
		if _, err := scenario.Read(strings.NewReader(in)); err == nil {
			t.Fatal("accepted invalid JSON or oversized input")
		}
	}
}

func TestCheckFindsLastExecutedWriter(t *testing.T) {
	st := sandbox(t)
	spawn(t, st, "Lift", "set y 3", "when flag then set y 5 else set y 2", "require interact", "set y 4")
	y := float32(5)
	spec := scenario.Scenario{Name: "guard", Checks: []scenario.Check{{Entity: "Lift", Tick: 1, Y: &y}}}
	run, err := spec.Start(st)
	must(t, err)
	must(t, run.Step(st))
	r := run.Report.Checks[0]
	if r.OK || r.Operation != 4 || r.Rule != 2 || r.Actual != float32(2) || !slices.Equal(r.Visited, []int{1, 2, 4, 5}) {
		t.Fatal(r)
	}
}

func TestReplayBetweenChecks(t *testing.T) {
	st := sandbox(t)
	button := spawn(t, st, "Button", "when interact then send 2")
	lamp := spawn(t, st, "Lamp", "when signal 2 then toggle", "when flag then move x 1")
	inputs := []scenario.Input{
		{Tick: 5, Entity: "Lamp", Action: "signal", Channel: 2},
		{Tick: 1, Entity: button.String(), Action: "interact"},
	}
	for _, n := range []int{0, scenario.MaxTicks + 1} {
		if _, err := scenario.StartReplay(st, inputs, n); err == nil {
			t.Fatal("accepted invalid duration", n)
		}
	}
	bad := slices.Clone(inputs)
	bad[0].Channel = 33
	if _, err := scenario.StartReplay(st, bad, 3); err == nil {
		t.Fatal("skipped validation of later input")
	}
	run, err := scenario.StartReplay(st, inputs, 4)
	must(t, err)
	first, err := run.StepTraced(st)
	must(t, err)
	if first[button].Sent != 2 || first[lamp].Received != 0 {
		t.Fatal("unexpected delivery", first)
	}
	draw, err := gameplay.MermaidTrace(st, first)
	must(t, err)
	if !strings.Contains(draw, "==>|sent| C2") || strings.Contains(draw, "|received|") || !strings.Contains(draw, "==>|no|") {
		t.Fatal(draw)
	}
	second, err := run.StepTraced(st)
	must(t, err)
	saved := second[lamp]
	if saved.Received != 2 || second[button].Sent != 0 {
		t.Fatal("lost next tick signal")
	}
	draw, err = gameplay.MermaidTrace(st, second)
	must(t, err)
	if !strings.Contains(draw, "C2 ==>|received|") || strings.Contains(draw, "|sent|") || !strings.Contains(draw, "==>|yes|") || !strings.Contains(draw, ":::visited") {
		t.Fatal(draw)
	}
	must(t, run.Step(st))
	last, err := run.StepTraced(st)
	must(t, err)
	obj, _ := st.Lookup(lamp)
	if !run.Done() || run.Report.Ticks != 4 || len(run.Report.Checks) != 0 || last[lamp].Received != 0 || saved.Received != 2 || st.Get(obj, world.TransformComponentID).(*world.Transform).Position[0] != 3 {
		t.Fatal(run.Report, last)
	}
	if traces, err := run.StepTraced(st); err == nil || traces != nil {
		t.Fatal("stale traces after end of replay")
	}
	if _, err := gameplay.MermaidTrace(st, map[uuid.UUID]gameplay.Trace{lamp: last[button]}); err == nil {
		t.Fatal("accepted a trace from a different graph")
	}
}
