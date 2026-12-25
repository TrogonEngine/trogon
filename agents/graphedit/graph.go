// Package graphedit lets an agent or a person propose an edit to a
// procedural layout graph, compares the edit across fixed seeds and hands
// the edited graph to the caller only after the user approves the
// proposal's digest.
//
// A graph uses the field names of the editor's .procgraph files without
// subgraphs or units: top-level nodes calling the scatter, thin, exclude
// and place:ASSET ops of github.com/trogonengine/trogon/procedural, a cell size
// and a region.
package graphedit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/procedural"
)

// Limits on a graph file.
const (
	MaxGraphBytes = 64 << 10
	MaxNodes      = 256
	maxName       = 64
)

// Box spans whole graph units. Min is inclusive and Max exclusive.
type Box struct {
	Min [3]int32 `json:"min"`
	Max [3]int32 `json:"max"`
}

func (b Box) layout() procedural.Box { return procedural.Box{Min: b.Min, Max: b.Max} }

func (b Box) String() string {
	return fmt.Sprintf("%d,%d,%d..%d,%d,%d", b.Min[0], b.Min[1], b.Min[2], b.Max[0], b.Max[1], b.Max[2])
}

// Node is a call of an op, or a constant when Op is empty. A constant sets
// exactly one of Scalar and Bounds and is a parameter a proposal may set.
type Node struct {
	ID     string   `json:"id"`
	Op     string   `json:"op,omitempty"`
	Inputs []string `json:"inputs,omitempty"`
	Scalar *int64   `json:"scalar,omitzero"`
	Bounds *Box     `json:"bounds,omitzero"`
}

// Graph is a procedural layout. Every output gives points or instances.
// Generation covers Region in square cells of Cell units.
type Graph struct {
	SchemaVersion int      `json:"schema_version"`
	Cell          int32    `json:"cell"`
	Region        Box      `json:"region"`
	Nodes         []Node   `json:"nodes"`
	Outputs       []string `json:"outputs"`
}

// Range bounds a scalar parameter, inclusive.
type Range struct{ Min, Max int64 }

// ranges are the scalar pins the procedural ops check when they run, with
// the bounds they accept: Scatter takes a spacing of 1 to 1<<20 and Thin
// keeps 0 to 1000 per mille. Exclude and Place take no scalars.
var ranges = map[[2]string]Range{
	{"scatter", "spacing"}: {1, 1 << 20},
	{"thin", "keep"}:       {0, 1000},
}

// ParamRange returns the bounds of a scalar pin of a built-in op.
func ParamRange(op, pin string) (Range, bool) {
	r, ok := ranges[[2]string{opKind(op), pin}]
	return r, ok
}

const placePrefix = "place:"

func opKind(name string) string {
	if strings.HasPrefix(name, placePrefix) {
		return "place"
	}
	return name
}

// op returns a built-in op by name.
func op(name string) (procedural.Op, bool) {
	for _, o := range []procedural.Op{procedural.Scatter, procedural.Thin, procedural.Exclude} {
		if o.Name == name {
			return o, true
		}
	}
	if asset, ok := strings.CutPrefix(name, placePrefix); ok && validName(asset) {
		return procedural.Place(name, asset), true
	}
	return procedural.Op{}, false
}

// validName accepts one line of printable text without "/" of up to 64
// characters.
func validName(s string) bool {
	return s != "" && len(s) <= 256 && !strings.Contains(s, "/") && validText(s, maxName)
}

func validText(s string, max int) bool {
	n := 0
	for _, r := range s {
		n++
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
	}
	return n > 0 && n <= max
}

// ParseGraph reads one graph and checks it as Check does.
func ParseGraph(data []byte) (*Graph, error) {
	if len(data) > MaxGraphBytes {
		return nil, errors.New("graph exceeds 64 KiB")
	}
	g := &Graph{}
	if err := json.Unmarshal(data, g, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("graph: %w", err)
	}
	if r := g.Check(); r != nil {
		return nil, r
	}
	return g, nil
}

// Encode returns the canonical bytes of g, the ones Digest hashes.
func (g *Graph) Encode() ([]byte, error) {
	return json.Marshal(g, json.Deterministic(true))
}

// Digest identifies the graph's content. A proposal names the digest of
// the graph it edits.
func (g *Graph) Digest() string {
	raw, err := g.Encode()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (g *Graph) clone() *Graph {
	c := *g
	c.Nodes = slices.Clone(g.Nodes)
	for i, n := range c.Nodes {
		c.Nodes[i].Inputs = slices.Clone(n.Inputs)
		if n.Scalar != nil {
			v := *n.Scalar
			c.Nodes[i].Scalar = &v
		}
		if n.Bounds != nil {
			b := *n.Bounds
			c.Nodes[i].Bounds = &b
		}
	}
	c.Outputs = slices.Clone(g.Outputs)
	return &c
}

func (g *Graph) node(id string) *Node {
	i := slices.IndexFunc(g.Nodes, func(n Node) bool { return n.ID == id })
	if i < 0 {
		return nil
	}
	return &g.Nodes[i]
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

func (n Node) valueString() string {
	if n.Scalar != nil {
		return fmt.Sprint(*n.Scalar)
	}
	if n.Bounds != nil {
		return n.Bounds.String()
	}
	return "?"
}

// layout converts g for the procedural compiler.
func (g *Graph) layout() procedural.Layout {
	l := procedural.Layout{Outputs: slices.Clone(g.Outputs)}
	var names []string
	for _, n := range g.Nodes {
		c := procedural.Call{ID: n.ID, Op: n.Op, Inputs: slices.Clone(n.Inputs)}
		if n.Op == "" {
			c.Value = n.value()
		} else if o, ok := op(n.Op); ok && !slices.Contains(names, o.Name) {
			names = append(names, o.Name)
			l.Ops = append(l.Ops, o)
		}
		l.Nodes = append(l.Nodes, c)
	}
	return l
}

// Kind classifies why a graph or proposal was rejected.
type Kind string

const (
	Malformed    Kind = "malformed"     // not a well-formed graph or edit
	Stale        Kind = "stale"         // the base digest is not the current graph's
	UnknownNode  Kind = "unknown node"  // the edit names a node the graph lacks
	UnknownPin   Kind = "unknown pin"   // the edit names a pin the node's op lacks
	OutOfRange   Kind = "out of range"  // a parameter is outside its op's bounds
	InvalidGraph Kind = "invalid graph" // the procedural compiler refuses the graph
)

// Rejection explains a refused graph or proposal. Nodes lists the IDs of
// the nodes at fault, sorted, when there are any.
type Rejection struct {
	Kind   Kind
	Nodes  []string
	Detail string
}

func (r *Rejection) Error() string {
	if len(r.Nodes) == 0 {
		return fmt.Sprintf("%s: %s", r.Kind, r.Detail)
	}
	return fmt.Sprintf("%s (%s): %s", r.Kind, strings.Join(r.Nodes, ", "), r.Detail)
}

func reject(k Kind, detail string, nodes ...string) *Rejection {
	nodes = slices.Compact(slices.Sorted(slices.Values(nodes)))
	if len(nodes) == 0 {
		nodes = nil
	}
	return &Rejection{Kind: k, Nodes: nodes, Detail: detail}
}

// Check returns the first problem of g, or nil: its shape, each node, the
// procedural compiler's verdict on edges, types and cycles, the scalar
// bounds of every op pin a constant feeds, and the cell grid.
func (g *Graph) Check() *Rejection {
	switch {
	case g.SchemaVersion != 1:
		return reject(Malformed, fmt.Sprintf("schema_version %d, want 1", g.SchemaVersion))
	case g.Cell < 1:
		return reject(Malformed, "cell size below 1")
	case len(g.Nodes) == 0 || len(g.Nodes) > MaxNodes:
		return reject(Malformed, fmt.Sprintf("graph needs 1 to %d nodes", MaxNodes))
	case len(g.Outputs) == 0:
		return reject(Malformed, "graph has no outputs")
	}
	for i, n := range g.Nodes {
		switch {
		case !validName(n.ID):
			return reject(Malformed, fmt.Sprintf("invalid node ID %q", n.ID))
		case slices.ContainsFunc(g.Nodes[:i], func(m Node) bool { return m.ID == n.ID }):
			return reject(Malformed, "duplicate node ID", n.ID)
		case n.Op == "" && (len(n.Inputs) > 0 || n.value().Type == 0):
			return reject(Malformed, "a constant needs a scalar or bounds and no inputs", n.ID)
		case n.Op != "" && (n.Scalar != nil || n.Bounds != nil):
			return reject(Malformed, "a call cannot also hold a constant", n.ID)
		case n.Bounds != nil && !nonEmpty(*n.Bounds):
			return reject(OutOfRange, fmt.Sprintf("bounds %s are empty", n.Bounds), n.ID)
		}
		if n.Op == "" {
			continue
		}
		if _, ok := op(n.Op); !ok {
			return reject(Malformed, fmt.Sprintf("unknown op %q", n.Op), n.ID)
		}
	}
	plan, err := procedural.CompileLayout(g.layout())
	if err != nil {
		return reject(InvalidGraph, err.Error(), compilerNodes(err.Error())...)
	}
	for _, o := range g.Outputs {
		n := g.node(o)
		if o, ok := op(n.Op); !ok || (o.Out != procedural.Points && o.Out != procedural.Instances) {
			return reject(InvalidGraph, "an output must give points or instances", n.ID)
		}
	}
	if r := g.checkRanges(); r != nil {
		return r
	}
	if _, err := plan.Cells(0, g.Cell, g.Region.layout()); err != nil {
		return reject(InvalidGraph, err.Error(), compilerNodes(err.Error())...)
	}
	return nil
}

func nonEmpty(b Box) bool {
	return b.Min[0] < b.Max[0] && b.Min[1] < b.Max[1] && b.Min[2] < b.Max[2]
}

// checkRanges reports every constant that feeds an op pin outside the
// pin's bounds.
func (g *Graph) checkRanges() *Rejection {
	var bad, lines []string
	for _, n := range g.Nodes {
		o, ok := op(n.Op)
		if !ok {
			continue
		}
		for k, from := range n.Inputs {
			r, ok := ParamRange(n.Op, o.In[k].Name)
			c := g.node(from)
			if !ok || c == nil || c.Scalar == nil {
				continue
			}
			if v := *c.Scalar; v < r.Min || v > r.Max {
				bad = append(bad, c.ID)
				lines = append(lines, fmt.Sprintf("%s = %d outside %d..%d for %s pin %s of %s", c.ID, v, r.Min, r.Max, opKind(n.Op), o.In[k].Name, n.ID))
			}
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return reject(OutOfRange, strings.Join(lines, "; "), bad...)
}

var (
	quotedNode = regexp.MustCompile(`node "([^"]+)"`)
	cyclePath  = regexp.MustCompile(`cycle: (.+)$`)
)

// compilerNodes lists the node IDs a procedural compiler error names: both
// ends of a bad connection, the node a missing input belongs to, or every
// node of a cycle.
func compilerNodes(msg string) []string {
	var ids []string
	for _, m := range quotedNode.FindAllStringSubmatch(msg, -1) {
		ids = append(ids, m[1])
	}
	if m := cyclePath.FindStringSubmatch(msg); m != nil {
		ids = append(ids, strings.Split(m[1], " -> ")...)
	}
	return ids
}

// encodeValues writes values in a fixed form for hashing.
func encodeValues(b *bytes.Buffer, vals []procedural.Value) {
	raw, _ := json.Marshal(vals, json.Deterministic(true))
	b.Write(raw)
}
