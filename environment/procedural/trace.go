package procedural

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
)

// TraceQuery selects an item in one named output. For a cell the index is
// local to that cell. Limit bounds retained node and pin records combined.
type TraceQuery struct {
	Output string
	Index  int
	Limit  int
}

// Trace describes one deterministic replay. It owns no generated buffers.
type Trace struct {
	Seed      uint64
	Cell      *Cell
	Output    string
	Index     int
	Nodes     []TraceNode // dependency order, including expanded subgraphs
	UnknownAt string      // spatial op without an unambiguous source mapping
}

type TraceInput struct{ Pin, Node string }

type TraceNode struct {
	ID, Op string
	Inputs []TraceInput
	Type   Type
	Count  int
	Hash   [32]byte
	Scalar int64
	Bounds Box
	// Point is present only along the selected item's path. Item is its
	// index at this node, which may differ from the final output index.
	Point *Point
	Item  int
	Asset string
}

// Trace replays only the requested output and its dependencies.
func (p *Plan) Trace(ctx context.Context, seed uint64, q TraceQuery) (Trace, error) {
	return p.trace(ctx, seed, q, nil, nil)
}

// Trace uses the current constants, including pending Set calls. It does
// not publish results or clear dirty cells.
func (c *Cells) Trace(ctx context.Context, cell Cell, q TraceQuery) (Trace, error) {
	if cell.X < c.min.X || cell.X > c.max.X || cell.Z < c.min.Z || cell.Z > c.max.Z {
		return Trace{}, fmt.Errorf("cell %v outside grid", cell)
	}
	return c.plan.trace(ctx, c.seed, q, c, &cell)
}

func (p *Plan) trace(ctx context.Context, seed uint64, q TraceQuery, cells *Cells, cell *Cell) (Trace, error) {
	if err := ctx.Err(); err != nil {
		return Trace{}, err
	}
	output := slices.Index(p.names, q.Output)
	if output < 0 || q.Index < 0 || q.Limit < 1 || q.Limit > 1<<16 {
		return Trace{}, fmt.Errorf("invalid output %q, item %d or trace budget %d", q.Output, q.Index, q.Limit)
	}
	root := p.outputs[output]
	if !spatial(p.steps[root].out) {
		return Trace{}, fmt.Errorf("output %q is not spatial", q.Output)
	}
	// Count before running any user op. The compiler puts every input before
	// its consumer, so one reverse pass includes shared dependencies once.
	active := make([]bool, root+1)
	active[root] = true
	budget := q.Limit
	for i := root; i >= 0; i-- {
		if !active[i] {
			continue
		}
		budget -= 1 + len(p.steps[i].inputs)
		if budget < 0 {
			return Trace{}, fmt.Errorf("trace budget %d exceeded at %q", q.Limit, p.steps[i].id)
		}
		for _, src := range p.steps[i].inputs {
			active[src] = true
		}
	}
	// Keep the original ID, seed and per-step windows. Exposing the branch's
	// intermediate values as outputs reuses the normal evaluator.
	var branch Plan
	var windows, original []Box
	var own Box
	if cells != nil {
		original, own = cells.windows(*cell)
	}
	remap := make([]int, root+1)
	for i, use := range active {
		if !use {
			continue
		}
		st := p.steps[i]
		st.inputs = slices.Clone(st.inputs)
		for j, src := range st.inputs {
			st.inputs[j] = remap[src]
		}
		if cells != nil {
			st.value = cells.consts[i]
			windows = append(windows, original[i])
		}
		remap[i] = len(branch.steps)
		branch.outputs = append(branch.outputs, remap[i])
		branch.steps = append(branch.steps, st)
	}
	values, err := branch.eval(ctx, seed, nil, windows)
	if err != nil {
		return Trace{}, err
	}
	last := len(values) - 1
	if cells != nil {
		values[last] = clip(values[last], own)
	}
	if q.Index >= itemCount(values[last]) {
		return Trace{}, fmt.Errorf("no item %d in output %q", q.Index, q.Output)
	}
	t := Trace{Seed: seed, Cell: cell, Output: q.Output, Index: q.Index, Nodes: make([]TraceNode, len(values))}
	target, item := last, q.Index
	for i := last; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return Trace{}, err
		}
		st, v := branch.steps[i], values[i]
		n := &t.Nodes[i]
		n.ID, n.Type, n.Count, n.Item = st.id, v.Type, itemCount(v), -1
		n.Hash = v.Hash()
		if v.Type == Scalar {
			n.Scalar = v.Scalar
		}
		if v.Type == Bounds {
			n.Bounds = v.Box
		}
		if st.op != nil {
			n.Op = st.op.Name
			n.Inputs = make([]TraceInput, len(st.inputs))
			for j, src := range st.inputs {
				n.Inputs[j] = TraceInput{st.op.In[j].Name, branch.steps[src].id}
			}
		}
		if i != target {
			continue
		}
		point := atPoint(v, item)
		n.Item, n.Point = item, &point
		if v.Type == Instances {
			n.Asset = v.Instances[item].Asset
		}
		if !slices.ContainsFunc(st.inputs, func(k int) bool { return spatial(values[k].Type) }) {
			continue
		}
		if st.op.Origin == nil {
			t.UnknownAt = st.id
			continue
		}
		args := make([]Value, len(st.inputs))
		for j, src := range st.inputs {
			args[j] = values[src]
		}
		pin, index := st.op.Origin(v, item, args)
		if pin == -1 && index == -1 {
			t.UnknownAt = st.id
			continue
		}
		if pin < 0 || pin >= len(args) || !spatial(args[pin].Type) || index < 0 || index >= itemCount(args[pin]) {
			return Trace{}, fmt.Errorf("node %q returned invalid source pin %d item %d", st.id, pin, index)
		}
		target, item = st.inputs[pin], index
	}
	if err := ctx.Err(); err != nil {
		return Trace{}, err
	}
	return t, nil
}

func itemCount(v Value) int {
	switch v.Type {
	case Points:
		return len(v.Points)
	case Instances:
		return len(v.Instances)
	}
	return 1
}

func atPoint(v Value, i int) Point {
	if v.Type == Points {
		return v.Points[i]
	}
	return v.Instances[i].Point
}

// Thin, Exclude and Place preserve the order of equal points. Match the
// occurrence as well as the position when an input contains duplicates.
func retainedPoint(v Value, i int, in []Value) (int, int) {
	p := atPoint(v, i)
	occurrence := 0
	for j := 0; j < i; j++ {
		if atPoint(v, j) == p {
			occurrence++
		}
	}
	for j, q := range in[0].Points {
		if p == q {
			if occurrence == 0 {
				return 0, j
			}
			occurrence--
		}
	}
	return -1, -1
}

// Hash digests the active typed data, including item order and asset names.
func (v Value) Hash() [32]byte {
	h := sha256.New()
	var buf [8]byte
	put := func(n int64) { binary.LittleEndian.PutUint64(buf[:], uint64(n)); h.Write(buf[:]) }
	put(int64(v.Type))
	switch v.Type {
	case Scalar:
		put(v.Scalar)
	case Bounds:
		for _, a := range [][3]int32{v.Box.Min, v.Box.Max} {
			for _, x := range a {
				put(int64(x))
			}
		}
	case Points, Instances:
		put(int64(itemCount(v)))
		for i := 0; i < itemCount(v); i++ {
			p := atPoint(v, i)
			put(int64(p.X))
			put(int64(p.Y))
			put(int64(p.Z))
			put(int64(p.Yaw))
			if v.Type == Instances {
				s := v.Instances[i].Asset
				put(int64(len(s)))
				h.Write([]byte(s))
			}
		}
	}
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}

// FirstMove returns the first operation whose tracked position changed.
// Compare matching selections. Do not attribute movement across a changed
// route, missing origin or incompatible graph.
func (t Trace) FirstMove(next Trace) (string, error) {
	if t.UnknownAt != "" || next.UnknownAt != "" || t.Output != next.Output || t.Index != next.Index || t.Seed != next.Seed ||
		(t.Cell == nil) != (next.Cell == nil) || t.Cell != nil && *t.Cell != *next.Cell ||
		len(t.Nodes) == 0 || len(t.Nodes) != len(next.Nodes) {
		return "", fmt.Errorf("incomplete or incompatible traces")
	}
	first := ""
	for i, a := range t.Nodes {
		b := next.Nodes[i]
		if a.ID != b.ID || a.Type != b.Type || a.Op != b.Op || !slices.Equal(a.Inputs, b.Inputs) || (a.Point == nil) != (b.Point == nil) {
			return "", fmt.Errorf("trace path changed at %q", a.ID)
		}
		if first == "" && a.Point != nil && a.Op != "" && (a.Point.X != b.Point.X || a.Point.Y != b.Point.Y || a.Point.Z != b.Point.Z) {
			first = a.ID
		}
	}
	return first, nil
}
