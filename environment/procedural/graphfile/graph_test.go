package graphfile

import (
	"github.com/trogonengine/trogon/environment/procedural"
	"testing"
)

func TestCallsIsolateInputsAndReuseOps(t *testing.T) {
	var l procedural.Layout
	nodes := []Node{{ID: "p", Op: "place:oak", Inputs: []string{"points"}}}
	a := Calls(&l, nodes)
	nodes[0].Inputs[0] = "other"
	b := Calls(&l, nodes)
	if a[0].Inputs[0] != "points" || b[0].Inputs[0] != "other" || len(l.Ops) != 1 {
		t.Fatalf("calls %v and %v, operations %v", a, b, l.Ops)
	}
}
