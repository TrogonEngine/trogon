package procgraph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
)

// Issue is the first problem [Check] finds. For an edge, From is the node
// that gives the value, To the node that takes it on Pin, and Want and Got
// the pin's type and the type From gives, when known. Node paths name
// subgraph members as "subgraph/node". A problem with a node alone, or
// with the graph, leaves From empty.
type Issue struct {
	From, To  string
	Pin       string
	Want, Got procedural.Type
	Reason    string
}

// Edge reports whether the issue is an invalid edge.
func (i *Issue) Edge() bool { return i.From != "" }

func (i *Issue) Error() string {
	switch {
	case i.Edge():
		return fmt.Sprintf("edge %s -> %s.%s: %s", i.From, i.To, i.Pin, i.Reason)
	case i.To != "":
		return fmt.Sprintf("node %s: %s", i.To, i.Reason)
	}
	return i.Reason
}

// scope is one list of nodes: a subgraph body with its pins, or the
// top level.
type scope struct {
	f      *File
	prefix string
	nodes  []graphfile.Node
	params map[string]procedural.Type
}

func (s *scope) path(id string) string {
	if s.prefix == "" {
		return id
	}
	return s.prefix + "/" + id
}

func (s *scope) find(id string) *graphfile.Node {
	i := slices.IndexFunc(s.nodes, func(n graphfile.Node) bool { return n.ID == id })
	if i < 0 {
		return nil
	}
	return &s.nodes[i]
}

func (f *File) subgraph(name string) *Subgraph {
	i := slices.IndexFunc(f.Subgraphs, func(s Subgraph) bool { return s.Name == name })
	if i < 0 {
		return nil
	}
	return &f.Subgraphs[i]
}

func (f *File) body(s *Subgraph) *scope {
	params := map[string]procedural.Type{}
	for _, p := range s.In {
		params[p.Name] = typeOf(p.Type)
	}
	return &scope{f: f, prefix: s.Name, nodes: s.Nodes, params: params}
}

// pins returns the inputs of an op or subgraph, or false for neither.
func (f *File) pins(name string) ([]procedural.Pin, bool) {
	if o, ok := graphfile.Builtin(name); ok {
		return o.In, true
	}
	s := f.subgraph(name)
	if s == nil {
		return nil, false
	}
	pins := make([]procedural.Pin, len(s.In))
	for i, p := range s.In {
		pins[i] = procedural.Pin{Name: p.Name, Type: typeOf(p.Type)}
	}
	return pins, true
}

// out returns the type that id gives in s, or 0 when it is unknown, such
// as for a missing node or a subgraph that calls itself.
func (s *scope) out(id string, stack []string) procedural.Type {
	if t, ok := s.params[id]; ok {
		return t
	}
	n := s.find(id)
	if n == nil {
		return 0
	}
	if n.Op == "" {
		return n.Value().Type
	}
	if o, ok := graphfile.Builtin(n.Op); ok {
		return o.Out
	}
	sub := s.f.subgraph(n.Op)
	if sub == nil || slices.Contains(stack, sub.Name) {
		return 0
	}
	return s.f.body(sub).out(sub.Output, append(stack, sub.Name))
}

// feeds reports whether from depends on to through the inputs in s.
func (s *scope) feeds(from, to string) bool {
	seen := map[string]bool{}
	todo := []string{from}
	for len(todo) > 0 {
		cur := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if cur == to {
			return true
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		if n := s.find(cur); n != nil {
			todo = append(todo, n.Inputs...)
		}
	}
	return false
}

func (s *scope) check() *Issue {
	for i, n := range s.nodes {
		at := s.path(n.ID)
		problem := func(format string, args ...any) *Issue {
			return &Issue{To: at, Reason: fmt.Sprintf(format, args...)}
		}
		switch _, param := s.params[n.ID]; {
		case n.ID == "" || strings.Contains(n.ID, "/"):
			return problem("invalid ID")
		case param || slices.ContainsFunc(s.nodes[:i], func(m graphfile.Node) bool { return m.ID == n.ID }):
			return problem("duplicate ID")
		case n.Op == "" && (len(n.Inputs) > 0 || n.Value().Type == 0):
			return problem("a constant needs scalar or bounds, and no inputs")
		case n.Op != "" && (n.Scalar != nil || n.Bounds != nil):
			return problem("a call cannot also hold a constant")
		}
		if n.Op == "" {
			continue
		}
		pins, ok := s.f.pins(n.Op)
		if !ok {
			return problem("unknown op %q", n.Op)
		}
		if len(pins) != len(n.Inputs) {
			return problem("got %d inputs, want %d", len(n.Inputs), len(pins))
		}
		for k, from := range n.Inputs {
			edge := &Issue{From: s.path(from), To: at, Pin: pins[k].Name, Want: pins[k].Type}
			if _, param := s.params[from]; !param && s.find(from) == nil {
				edge.Reason = "no such node"
				return edge
			}
			edge.Got = s.out(from, []string{s.prefix})
			if edge.Got != 0 && edge.Got != edge.Want {
				edge.Reason = fmt.Sprintf("pin wants %s, node gives %s", edge.Want, edge.Got)
				return edge
			}
			if s.feeds(from, n.ID) {
				edge.Reason = "closes a cycle"
				return edge
			}
		}
	}
	return nil
}

// Check returns the first problem of f, or nil. It walks the subgraphs,
// then the top-level nodes, in file order. Within a node it checks the
// node itself, then each input edge in order: an edge is invalid when its
// source is missing, its type does not match the pin, or it closes a
// cycle. It then checks the outputs, and finally anything else the
// procedural compiler or the cell grid refuses.
func Check(f *File) *Issue {
	for i, s := range f.Subgraphs {
		switch _, builtin := graphfile.Builtin(s.Name); {
		case s.Name == "" || strings.Contains(s.Name, "/"):
			return &Issue{To: s.Name, Reason: "invalid subgraph name"}
		case builtin || slices.ContainsFunc(f.Subgraphs[:i], func(t Subgraph) bool { return t.Name == s.Name }):
			return &Issue{To: s.Name, Reason: "duplicate op name"}
		}
		for _, p := range s.In {
			if typeOf(p.Type) == 0 {
				return &Issue{To: s.Name, Pin: p.Name, Reason: fmt.Sprintf("pin %q has unknown type %q", p.Name, p.Type)}
			}
		}
		body := f.body(&f.Subgraphs[i])
		if issue := body.check(); issue != nil {
			return issue
		}
		if _, param := body.params[s.Output]; !param && body.find(s.Output) == nil {
			return &Issue{To: s.Name, Reason: fmt.Sprintf("missing output %q", s.Output)}
		}
	}
	top := &scope{f: f, nodes: f.Nodes}
	if issue := top.check(); issue != nil {
		return issue
	}
	if len(f.Outputs) == 0 {
		return &Issue{Reason: "no outputs"}
	}
	for i, o := range f.Outputs {
		switch t := top.out(o, nil); {
		case top.find(o) == nil:
			return &Issue{To: o, Reason: "output names no node"}
		case slices.Contains(f.Outputs[:i], o):
			return &Issue{To: o, Reason: "duplicate output"}
		case t != 0 && t != procedural.Points && t != procedural.Instances:
			return &Issue{To: o, Reason: fmt.Sprintf("output gives %s, want points or instances", t)}
		}
	}
	plan, err := procedural.CompileLayout(f.layout(f.Outputs))
	if err == nil {
		_, err = plan.Cells(0, f.Cell, f.Region.Bounds())
	}
	if err != nil {
		return &Issue{Reason: err.Error()}
	}
	return nil
}
