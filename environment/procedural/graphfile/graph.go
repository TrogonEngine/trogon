// Package graphfile defines the shared nodes of .procgraph layouts.
// Studio adds units and subgraphs. Agent proposals accept only a restricted
// set of nodes and validate limits before compiling a layout.
package graphfile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Box spans whole graph units. Min is inclusive and Max exclusive.
type Box struct {
	Min [3]int32 `json:"min"`
	Max [3]int32 `json:"max"`
}

// Bounds returns the corresponding region in the evaluator.
func (b Box) Bounds() procedural.Box { return procedural.Box{Min: b.Min, Max: b.Max} }

func (b Box) String() string {
	return fmt.Sprintf("%d,%d,%d..%d,%d,%d", b.Min[0], b.Min[1], b.Min[2], b.Max[0], b.Max[1], b.Max[2])
}

// Node is a call of an operation or subgraph, or a constant when Op is empty. A constant sets
// exactly one of Scalar and Bounds.
type Node struct {
	ID     string   `json:"id"`
	Op     string   `json:"op,omitempty"`
	Inputs []string `json:"inputs,omitempty"`
	Scalar *int64   `json:"scalar,omitzero"`
	Bounds *Box     `json:"bounds,omitzero"`
}

// Value returns the node's constant or the zero value for an absent or
// ambiguous constant. The caller supplies the diagnostic for invalid input.
func (n Node) Value() procedural.Value {
	switch {
	case n.Scalar != nil && n.Bounds == nil:
		return procedural.Value{Type: procedural.Scalar, Scalar: *n.Scalar}
	case n.Bounds != nil && n.Scalar == nil:
		return procedural.Value{Type: procedural.Bounds, Box: n.Bounds.Bounds()}
	}
	return procedural.Value{}
}

// PlacePrefix introduces the asset name of a placement operation.
const PlacePrefix = "place:"

// Builtin returns a built-in op by name.
func Builtin(name string) (procedural.Op, bool) {
	for _, o := range []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude} {
		if o.Name == name {
			return o, true
		}
	}
	if asset, ok := strings.CutPrefix(name, PlacePrefix); ok && asset != "" {
		return procedural.Place(name, asset), true
	}
	return procedural.Op{}, false
}

// Calls converts one scope and registers its built-ins once per layout.
// Copy inputs so changing a graph cannot alter a previously compiled run.
func Calls(layout *procedural.Layout, nodes []Node) []procedural.Call {
	calls := make([]procedural.Call, len(nodes))
	for i, n := range nodes {
		c := procedural.Call{ID: n.ID, Op: n.Op, Inputs: slices.Clone(n.Inputs)}
		if n.Op == "" {
			c.Value = n.Value()
		} else if op, ok := Builtin(n.Op); ok && !slices.ContainsFunc(layout.Ops, func(existing procedural.Op) bool { return existing.Name == op.Name }) {
			layout.Ops = append(layout.Ops, op)
		}
		calls[i] = c
	}
	return calls
}
