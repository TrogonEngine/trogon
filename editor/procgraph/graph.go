// Package procgraph attaches a procedural layout graph to a scene. It reads
// the graph file a scene names, finds the first invalid edge, regenerates
// one branch cell by cell, applies hand edits to the generated instances
// and lists the entities a bake adds to the scene.
//
// A scene attaches a graph with an opaque "procedural.graph" component on
// one entity, the host:
//
//	"procedural.graph": {"source": "graphs/grove.procgraph", "seed": 7,
//	                     "overrides": {"forest/3,-5": {"asset": "pine", "position": [3.5, 0, -5], "yaw": 40}}}
//
// The source is a .procgraph file relative to the project root. Overrides
// hold the hand edits (see [Compose]) and change with the scene's undo
// history like any other edit.
package procgraph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/procedural"
)

// Component is the opaque scene component that attaches a graph.
const Component = "procedural.graph"

// Box spans whole graph units. Min is inclusive and Max exclusive.
type Box struct {
	Min [3]int32 `json:"min"`
	Max [3]int32 `json:"max"`
}

func (b Box) layout() procedural.Box { return procedural.Box{Min: b.Min, Max: b.Max} }

// Node is a call of an op or a subgraph, or a constant when Op is empty.
// A constant sets exactly one of Scalar and Bounds.
type Node struct {
	ID     string   `json:"id"`
	Op     string   `json:"op,omitempty"`
	Inputs []string `json:"inputs,omitempty"`
	Scalar *int64   `json:"scalar,omitempty"`
	Bounds *Box     `json:"bounds,omitempty"`
}

// Pin is a typed subgraph input: scalar, bounds, points or instances.
type Pin struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Subgraph is a reusable group of nodes called like an op.
type Subgraph struct {
	Name   string `json:"name"`
	In     []Pin  `json:"in"`
	Nodes  []Node `json:"nodes"`
	Output string `json:"output"`
}

// File is a .procgraph source. The ops are scatter, thin and exclude from
// the procedural module, plus place:ASSET, which puts ASSET on every point.
// Each output must give points or instances. Generation covers Region in
// square cells of Cell units, and one unit is Unit metres (default 1).
type File struct {
	SchemaVersion int        `json:"schema_version"`
	Unit          float32    `json:"unit,omitzero"`
	Cell          int32      `json:"cell"`
	Region        Box        `json:"region"`
	Subgraphs     []Subgraph `json:"subgraphs,omitempty"`
	Nodes         []Node     `json:"nodes"`
	Outputs       []string   `json:"outputs"`
}

// Parse reads a .procgraph file. Unknown members are errors.
func Parse(data []byte) (*File, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	f := &File{}
	if err := dec.Decode(f); err != nil {
		return nil, fmt.Errorf("procgraph: %w", err)
	}
	if dec.More() {
		return nil, errors.New("procgraph: trailing data")
	}
	if f.SchemaVersion != 1 {
		return nil, fmt.Errorf("procgraph: schema_version %d, want 1", f.SchemaVersion)
	}
	if f.Unit == 0 {
		f.Unit = 1
	}
	if !(f.Unit > 0) {
		return nil, fmt.Errorf("procgraph: unit %g must be positive", f.Unit)
	}
	return f, nil
}

// CheckSource reports whether a host's source names a project file.
func CheckSource(source string) error {
	if !filepath.IsLocal(source) || strings.Contains(source, "\\") || filepath.Ext(source) != ".procgraph" {
		return fmt.Errorf("procgraph: source %q is not a project-relative .procgraph file", source)
	}
	return nil
}

func typeOf(name string) procedural.Type {
	for t := procedural.Scalar; t <= procedural.Instances; t++ {
		if t.String() == name {
			return t
		}
	}
	return 0
}

const placePrefix = "place:"

// op returns a built-in op by name.
func op(name string) (procedural.Op, bool) {
	for _, o := range []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude} {
		if o.Name == name {
			return o, true
		}
	}
	if asset, ok := strings.CutPrefix(name, placePrefix); ok && asset != "" {
		return procedural.Place(name, asset), true
	}
	return procedural.Op{}, false
}

func (n Node) value() procedural.Value {
	switch {
	case n.Scalar != nil && n.Bounds == nil:
		return procedural.Value{Type: procedural.Scalar, Scalar: *n.Scalar}
	case n.Bounds != nil && n.Scalar == nil:
		return procedural.Value{Type: procedural.Bounds, Box: n.Bounds.layout()}
	}
	return procedural.Value{}
}

func calls(nodes []Node) []procedural.Call {
	out := make([]procedural.Call, len(nodes))
	for i, n := range nodes {
		out[i] = procedural.Call{ID: n.ID, Op: n.Op, Inputs: n.Inputs}
		if n.Op == "" {
			out[i].Value = n.value()
		}
	}
	return out
}

// layout converts f into a procedural layout with the given outputs. Only
// the built-in ops that f names are included.
func (f *File) layout(outputs []string) procedural.Layout {
	l := procedural.Layout{Nodes: calls(f.Nodes), Outputs: outputs}
	var names []string
	use := func(nodes []Node) {
		for _, n := range nodes {
			if o, ok := op(n.Op); ok && !slices.Contains(names, o.Name) {
				names = append(names, o.Name)
				l.Ops = append(l.Ops, o)
			}
		}
	}
	use(f.Nodes)
	for _, s := range f.Subgraphs {
		use(s.Nodes)
		sub := procedural.Subgraph{Name: s.Name, Nodes: calls(s.Nodes), Output: s.Output}
		for _, p := range s.In {
			sub.In = append(sub.In, procedural.Pin{Name: p.Name, Type: typeOf(p.Type)})
		}
		l.Subgraphs = append(l.Subgraphs, sub)
	}
	return l
}

// node returns the top-level node with the given ID.
func (f *File) node(id string) *Node {
	i := slices.IndexFunc(f.Nodes, func(n Node) bool { return n.ID == id })
	if i < 0 {
		return nil
	}
	return &f.Nodes[i]
}

// reach returns the top-level nodes reachable from id by following edges
// forward (to its consumers) or back (to its inputs), including id.
func (f *File) reach(id string, forward bool) map[string]bool {
	seen := map[string]bool{id: true}
	for todo := []string{id}; len(todo) > 0; {
		cur := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, n := range f.Nodes {
			var next []string
			switch {
			case forward && slices.Contains(n.Inputs, cur):
				next = []string{n.ID}
			case !forward && n.ID == cur:
				next = n.Inputs
			}
			for _, m := range next {
				if !seen[m] {
					seen[m] = true
					todo = append(todo, m)
				}
			}
		}
	}
	return seen
}

// Downstream returns, in file order, the outputs that depend on the
// top-level node id, including id itself when it is an output.
func (f *File) Downstream(id string) ([]string, error) {
	if f.node(id) == nil {
		return nil, fmt.Errorf("procgraph: no node %q", id)
	}
	seen := f.reach(id, true)
	var out []string
	for _, o := range f.Outputs {
		if seen[o] {
			out = append(out, o)
		}
	}
	return out, nil
}
