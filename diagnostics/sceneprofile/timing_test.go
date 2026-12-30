package sceneprofile

import (
	"testing"
	"uuid"
)

func TestTimingSnapshot(t *testing.T) {
	first, late := uuid.NewV4(), uuid.NewV4()
	timings := make(Timings)
	graph, script := timings.Observer(false), timings.Observer(true)
	graph(first)()
	rows := []Object{{ID: first}, {ID: late}}
	timings.Apply(rows)
	copy := rows[0].LogicCost
	if copy.LogicCalls != 1 || copy.LogicNS != copy.LogicPeakNS || rows[1].LogicCost != (LogicCost{}) {
		t.Fatal(rows)
	}
	script(late)()
	script(late)()
	graph(first)()
	if rows[0].LogicCost != copy || rows[1].ScriptCalls != 0 {
		t.Fatal("a published snapshot changed")
	}
	timings.Apply(rows)
	if x, y := rows[0], rows[1]; x.LogicCalls != 2 || y.ScriptCalls != 2 || x.LogicNS < x.LogicPeakNS || y.ScriptNS < y.ScriptPeakNS || x.ScriptCalls != 0 || y.LogicCalls != 0 {
		t.Fatal(rows)
	}
	if n := testing.AllocsPerRun(100, func() { graph(first)(); script(late)() }); n != 0 {
		t.Fatalf("%.1f allocations for repeated handlers", n)
	}
}
