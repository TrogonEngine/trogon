package procgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/procedural/graphfile"
)

// Instance is one generated placement. Key is stable across runs: the
// output, then the X,Z of the point in graph units, with "#2", "#3" and so
// on for further instances at the same point.
type Instance struct {
	Key, Output, Asset string
	Position           [3]float32 // metres
	Yaw                int32      // degrees
	Cell               procedural.Cell
}

// Change describes how one output was regenerated.
type Change struct {
	Output                string
	Cells                 []procedural.Cell // evaluated, in cell order
	Total                 int               // cells in the region
	Rebuilt               bool              // the branch changed shape and ran whole
	Added, Removed, Moved int
}

// Report lists the outputs a run regenerated, in file order.
type Report struct {
	Node    string // the re-run node; empty for a full run
	Changes []Change
}

func (r Report) String() string {
	if len(r.Changes) == 0 {
		return "no outputs downstream"
	}
	parts := make([]string, len(r.Changes))
	for i, c := range r.Changes {
		parts[i] = fmt.Sprintf("%s %d/%d cells +%d -%d ~%d", c.Output, len(c.Cells), c.Total, c.Added, c.Removed, c.Moved)
	}
	return strings.Join(parts, "    ")
}

// branch is the state of one output: its own plan and cells, so that
// re-running one output never evaluates another.
type branch struct {
	name   string
	shape  string
	consts map[string]procedural.Value // the top-level constants it last used
	cells  *procedural.Cells
	total  int
	items  []Instance
}

// Generator keeps the generated instances of every output.
type Generator struct {
	seed uint64
	outs []*branch
}

// New checks f and generates every output.
func New(ctx context.Context, f *File, seed uint64) (*Generator, Report, error) {
	if issue := Check(f); issue != nil {
		return nil, Report{}, issue
	}
	g := &Generator{seed: seed}
	var r Report
	for _, o := range f.Outputs {
		b, c, err := g.build(ctx, f, o, nil)
		if err != nil {
			return nil, Report{}, err
		}
		g.outs = append(g.outs, b)
		r.Changes = append(r.Changes, c)
	}
	return g, r, nil
}

// Rerun regenerates only the outputs downstream of the top-level node id,
// from f as it is now. Other outputs keep their last result, even where f
// changed them. When a branch keeps its shape, only its changed constants
// are set, so only the cells they reach are evaluated. A branch whose
// nodes, edges, subgraphs or grid changed runs whole. Outputs that f no
// longer lists are dropped. If an output fails to evaluate, Rerun returns
// the error and retains every previous output and its constants.
func (g *Generator) Rerun(ctx context.Context, f *File, id string) (Report, error) {
	if issue := Check(f); issue != nil {
		return Report{}, issue
	}
	down, err := f.Downstream(id)
	if err != nil {
		return Report{}, err
	}
	r := Report{Node: id}
	var outs []*branch
	for _, o := range f.Outputs {
		old := g.branch(o)
		if !slices.Contains(down, o) {
			if old != nil {
				outs = append(outs, old)
			}
			continue
		}
		var c Change
		if old != nil && old.shape == shape(f, o) {
			// Earlier outputs must not change if a later one fails.
			candidate := *old
			candidate.cells = old.cells.Fork()
			old = &candidate
			c, err = g.update(ctx, f, old)
		} else {
			var b *branch
			b, c, err = g.build(ctx, f, o, old)
			old = b
		}
		if err != nil {
			return Report{}, err
		}
		outs = append(outs, old)
		r.Changes = append(r.Changes, c)
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	g.outs = outs
	return r, nil
}

// Trace replays one generated item from its last successful branch. Hand
// edits and orphans belong to the scene and do not alter this provenance.
func (g *Generator) Trace(ctx context.Context, key string, limit int) (procedural.Trace, error) {
	for _, b := range g.outs {
		index := 0
		for i, item := range b.items {
			if i > 0 && b.items[i-1].Cell != item.Cell {
				index = 0
			}
			if item.Key == key {
				return b.cells.Trace(ctx, item.Cell, procedural.TraceQuery{Output: b.name, Index: index, Limit: limit})
			}
			index++
		}
	}
	return procedural.Trace{}, fmt.Errorf("no generated instance %q", key)
}

func (g *Generator) branch(name string) *branch {
	for _, b := range g.outs {
		if b.name == name {
			return b
		}
	}
	return nil
}

// Instances returns every output's instances, outputs in file order and
// each in cell order.
func (g *Generator) Instances() []Instance {
	var out []Instance
	for _, b := range g.outs {
		out = append(out, b.items...)
	}
	return out
}

// shape is the branch with its top-level constant values blanked: equal
// shapes differ only in constants that Cells.Set can change.
func shape(f *File, output string) string {
	c := *f
	c.Outputs = []string{output}
	c.Nodes = make([]graphfile.Node, len(f.Nodes))
	for i, n := range f.Nodes {
		if n.Scalar != nil {
			n.Scalar = new(int64)
		}
		if n.Bounds != nil {
			n.Bounds = &graphfile.Box{}
		}
		c.Nodes[i] = n
	}
	b, _ := json.Marshal(c)
	return string(b)
}

// constants returns the top-level constants that feed output.
func constants(f *File, output string) map[string]procedural.Value {
	out := map[string]procedural.Value{}
	for id := range f.reach(output, false) {
		if n := f.node(id); n != nil && n.Op == "" {
			out[id] = n.Value()
		}
	}
	return out
}

func (g *Generator) build(ctx context.Context, f *File, output string, old *branch) (*branch, Change, error) {
	plan, err := procedural.CompileLayout(f.layout([]string{output}))
	if err != nil {
		return nil, Change{}, err
	}
	cells, err := plan.Cells(g.seed, f.Cell, f.Region.Bounds())
	if err != nil {
		return nil, Change{}, err
	}
	done, err := cells.Update(ctx, 0)
	if err != nil {
		return nil, Change{}, fmt.Errorf("output %s: %w", output, err)
	}
	b := &branch{name: output, shape: shape(f, output), consts: constants(f, output), cells: cells, total: len(done)}
	b.items = instances(f, output, cells.Result()[0])
	c := Change{Output: output, Cells: done, Total: b.total, Rebuilt: old != nil}
	var before []Instance
	if old != nil {
		before = old.items
	}
	c.Added, c.Removed, c.Moved = diff(before, b.items)
	return b, c, nil
}

func (g *Generator) update(ctx context.Context, f *File, b *branch) (Change, error) {
	now := constants(f, b.name)
	for id, v := range now {
		if reflect.DeepEqual(b.consts[id], v) {
			continue
		}
		if err := b.cells.Set(id, v); err != nil {
			return Change{}, err
		}
	}
	done, err := b.cells.Update(ctx, 0)
	if err != nil {
		return Change{}, fmt.Errorf("output %s: %w", b.name, err)
	}
	b.consts = now
	items := instances(f, b.name, b.cells.Result()[0])
	c := Change{Output: b.name, Cells: done, Total: b.total}
	c.Added, c.Removed, c.Moved = diff(b.items, items)
	b.items = items
	return c, nil
}

func floorDiv(a, b int32) int32 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func instances(f *File, output string, v procedural.Value) []Instance {
	pts := v.Instances
	if v.Type == procedural.Points {
		pts = make([]procedural.Instance, len(v.Points))
		for i, p := range v.Points {
			pts[i] = procedural.Instance{Point: p, Asset: output}
		}
	}
	seen := map[string]int{}
	out := make([]Instance, len(pts))
	for i, p := range pts {
		key := fmt.Sprintf("%s/%d,%d", output, p.X, p.Z)
		seen[key]++
		if n := seen[key]; n > 1 {
			key = fmt.Sprintf("%s#%d", key, n)
		}
		out[i] = Instance{
			Key: key, Output: output, Asset: p.Asset, Yaw: p.Yaw,
			Position: [3]float32{float32(p.X) * f.Unit, float32(p.Y) * f.Unit, float32(p.Z) * f.Unit},
			Cell:     procedural.Cell{X: floorDiv(p.X, f.Cell), Z: floorDiv(p.Z, f.Cell)},
		}
	}
	return out
}

func diff(before, after []Instance) (added, removed, moved int) {
	old := make(map[string]Instance, len(before))
	for _, in := range before {
		old[in.Key] = in
	}
	for _, in := range after {
		prev, ok := old[in.Key]
		switch {
		case !ok:
			added++
		case prev != in:
			moved++
		}
		delete(old, in.Key)
	}
	return added, len(old), moved
}
