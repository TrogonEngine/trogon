package procedural

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Type names the data carried by a pin.
type Type uint8

const (
	Scalar Type = iota + 1
	Bounds
	Points
	Instances
)

func (t Type) String() string {
	switch t {
	case Scalar:
		return "scalar"
	case Bounds:
		return "bounds"
	case Points:
		return "points"
	case Instances:
		return "instances"
	}
	return fmt.Sprintf("type(%d)", uint8(t))
}

func (t Type) valid() bool { return t >= Scalar && t <= Instances }

// Box spans whole units. Min is inclusive and Max exclusive.
type Box struct{ Min, Max [3]int32 }

// Point is a placement with a yaw in degrees, 0 to 359.
type Point struct{ X, Y, Z, Yaw int32 }

// Instance places one asset at a point.
type Instance struct {
	Point
	Asset string
}

// Value holds the field that matches Type. Evaluators must not modify
// the slices of their inputs: other nodes may share them.
type Value struct {
	Type      Type
	Scalar    int64
	Box       Box
	Points    []Point
	Instances []Instance
}

// Pin is a named, typed input.
type Pin struct {
	Name string
	Type Type
}

// Op is a reusable node kind. Eval receives one value per pin, in order,
// and must return a value of type Out.
//
// Cells evaluates ops one window at a time. An output point may depend
// only on input points at most Reach units away on X and Z, and changing
// a bounds input from A to B may change only the output inside A or B,
// grown by Reach. Ops that turn points or instances into a scalar or
// bounds cannot be split into cells.
type Op struct {
	Name  string
	In    []Pin
	Out   Type
	Reach int32
	Eval  func(Context, []Value) (Value, error)
	// Origin optionally maps a visible output item to its input pin and item
	// index for tracing. Only queried during replay, after window clipping.
	// Return -1, -1 when a spatial input cannot be attributed unambiguously.
	Origin func(output Value, index int, inputs []Value) (pin, item int)
}

// Call places an op or a subgraph under a stable ID. Inputs name other
// calls in the same graph or, inside a subgraph, its pins. A call without
// an Op is a constant that yields Value.
type Call struct {
	ID     string
	Op     string
	Inputs []string
	Value  Value
}

// Subgraph is reusable like an op. Its pins act as calls inside it and
// Output names the call it returns.
type Subgraph struct {
	Name   string
	In     []Pin
	Nodes  []Call
	Output string
}

// Layout is a typed graph over shared ops and subgraphs.
type Layout struct {
	Ops       []Op
	Subgraphs []Subgraph
	Nodes     []Call
	Outputs   []string
}

// Context scopes random streams to a node path such as "forest/spread/grid".
type Context struct {
	Seed     uint64
	node     string
	window   Box
	windowed bool
}

// Node is the full path of the evaluated call.
func (c Context) Node() string { return c.node }

// Window is the X/Z area whose output is kept when Cells evaluates the
// call. Points outside it are dropped, so ops may skip them.
func (c Context) Window() (Box, bool) { return c.window, c.windowed }

// RandomAt uses absolute coordinates so overlapping areas agree.
func (c Context) RandomAt(x, z int32, channel uint32) uint64 {
	return random(c.Seed, c.node, x, z, channel)
}

const maxSteps = 4096

type step struct {
	id     string
	op     *Op
	value  Value
	inputs []int
	out    Type
}

// Plan is a validated layout with subgraphs expanded.
type Plan struct {
	steps   []step
	outputs []int
	names   []string
}

type compiler struct {
	ops   map[string]*Op
	subs  map[string]*Subgraph
	steps []step
}

type scope struct {
	prefix string
	calls  map[string]*Call
	params map[string]int
	slots  map[string]int
	path   []string
	subs   []string
}

func (s *scope) name(id string) string {
	if s.prefix == "" {
		return id
	}
	return s.prefix + "/" + id
}

// CompileLayout checks every op, subgraph and call, including unused ones,
// then schedules only what feeds the outputs.
func CompileLayout(l Layout) (*Plan, error) {
	c := &compiler{ops: map[string]*Op{}, subs: map[string]*Subgraph{}}
	for i := range l.Ops {
		op := &l.Ops[i]
		if op.Name == "" || op.Eval == nil || !op.Out.valid() || op.Reach < 0 {
			return nil, fmt.Errorf("invalid op %q", op.Name)
		}
		if err := checkPins(op.Name, op.In); err != nil {
			return nil, err
		}
		if c.ops[op.Name] != nil {
			return nil, fmt.Errorf("duplicate op %q", op.Name)
		}
		c.ops[op.Name] = op
	}
	for i := range l.Subgraphs {
		sub := &l.Subgraphs[i]
		if sub.Name == "" || strings.Contains(sub.Name, "/") || sub.Output == "" {
			return nil, fmt.Errorf("invalid subgraph %q", sub.Name)
		}
		if err := checkPins(sub.Name, sub.In); err != nil {
			return nil, err
		}
		if c.ops[sub.Name] != nil || c.subs[sub.Name] != nil {
			return nil, fmt.Errorf("duplicate op %q", sub.Name)
		}
		c.subs[sub.Name] = sub
	}
	for i := range l.Subgraphs {
		if err := c.validate(&l.Subgraphs[i]); err != nil {
			return nil, err
		}
	}
	if len(l.Outputs) == 0 || len(l.Outputs) > len(l.Nodes) {
		return nil, fmt.Errorf("expected at least one distinct output")
	}
	c.steps = c.steps[:0]
	s, err := c.scope("", l.Nodes, nil, nil)
	if err != nil {
		return nil, err
	}
	p := &Plan{names: slices.Clone(l.Outputs)}
	for i, id := range l.Outputs {
		if slices.Contains(l.Outputs[:i], id) {
			return nil, fmt.Errorf("duplicate output %q", id)
		}
		if s.calls[id] == nil {
			return nil, fmt.Errorf("missing output %q", id)
		}
		slot, err := c.resolve(s, id)
		if err != nil {
			return nil, err
		}
		p.outputs = append(p.outputs, slot)
	}
	active := len(c.steps)
	for _, n := range l.Nodes {
		if _, err := c.resolve(s, n.ID); err != nil {
			return nil, err
		}
	}
	// A subgraph may ignore a pin. Its arguments still need validation,
	// but only execute steps the resolved outputs transitively read.
	used := make([]bool, active)
	for _, i := range p.outputs {
		used[i] = true
	}
	for i := active - 1; i >= 0; i-- {
		if used[i] {
			for _, in := range c.steps[i].inputs {
				used[in] = true
			}
		}
	}
	remap := make([]int, active)
	for i, keep := range used {
		if !keep {
			continue
		}
		st := c.steps[i]
		for j, in := range st.inputs {
			st.inputs[j] = remap[in]
		}
		remap[i] = len(p.steps)
		p.steps = append(p.steps, st)
	}
	for i, slot := range p.outputs {
		p.outputs[i] = remap[slot]
	}
	return p, nil
}

func checkPins(owner string, pins []Pin) error {
	for i, p := range pins {
		if p.Name == "" || strings.Contains(p.Name, "/") || !p.Type.valid() {
			return fmt.Errorf("%q: invalid pin %q", owner, p.Name)
		}
		if slices.ContainsFunc(pins[:i], func(q Pin) bool { return q.Name == p.Name }) {
			return fmt.Errorf("%q: duplicate pin %q", owner, p.Name)
		}
	}
	return nil
}

// validate checks a subgraph on its own, with placeholders for its pins.
func (c *compiler) validate(sub *Subgraph) error {
	c.steps = c.steps[:0]
	params := map[string]int{}
	for _, p := range sub.In {
		params[p.Name] = c.add(step{id: sub.Name + "/" + p.Name, out: p.Type})
	}
	s, err := c.subScope(sub.Name, sub, params, nil)
	if err != nil {
		return err
	}
	for _, n := range sub.Nodes {
		if _, err := c.resolve(s, n.ID); err != nil {
			return err
		}
	}
	return nil
}

// A nested call may reach a subgraph before validate visits its definition.
func (c *compiler) subScope(prefix string, sub *Subgraph, params map[string]int, parents []string) (*scope, error) {
	s, err := c.scope(prefix, sub.Nodes, params, append(slices.Clone(parents), sub.Name))
	if err != nil {
		return nil, err
	}
	if _, ok := params[sub.Output]; !ok && s.calls[sub.Output] == nil {
		return nil, fmt.Errorf("subgraph %q: missing output %q", sub.Name, sub.Output)
	}
	return s, nil
}

func (c *compiler) scope(prefix string, nodes []Call, params map[string]int, subs []string) (*scope, error) {
	s := &scope{prefix: prefix, calls: map[string]*Call{}, params: params, slots: map[string]int{}, subs: subs}
	for i := range nodes {
		n := &nodes[i]
		if n.ID == "" || strings.Contains(n.ID, "/") {
			return nil, fmt.Errorf("invalid node %q", s.name(n.ID))
		}
		if _, ok := params[n.ID]; ok || s.calls[n.ID] != nil {
			return nil, fmt.Errorf("duplicate node %q", s.name(n.ID))
		}
		s.calls[n.ID] = n
	}
	return s, nil
}

func (c *compiler) add(st step) int {
	c.steps = append(c.steps, st)
	return len(c.steps) - 1
}

func (c *compiler) resolve(s *scope, id string) (int, error) {
	if slot, ok := s.params[id]; ok {
		return slot, nil
	}
	if slot, ok := s.slots[id]; ok {
		if slot < 0 {
			loop := append(slices.Clone(s.path[slices.Index(s.path, id):]), id)
			for i, n := range loop {
				loop[i] = s.name(n)
			}
			return 0, fmt.Errorf("cycle: %s", strings.Join(loop, " -> "))
		}
		return slot, nil
	}
	n := s.calls[id]
	full := s.name(id)
	s.slots[id] = -1
	s.path = append(s.path, id)
	ins := make([]int, 0, len(n.Inputs))
	for _, dep := range n.Inputs {
		if _, ok := s.params[dep]; !ok && s.calls[dep] == nil {
			return 0, fmt.Errorf("node %q: missing input %q", full, s.name(dep))
		}
		slot, err := c.resolve(s, dep)
		if err != nil {
			return 0, err
		}
		ins = append(ins, slot)
	}
	s.path = s.path[:len(s.path)-1]
	if len(c.steps) >= maxSteps {
		return 0, fmt.Errorf("node %q: more than %d expanded nodes", full, maxSteps)
	}
	var slot int
	switch op, sub := c.ops[n.Op], c.subs[n.Op]; {
	case n.Op == "":
		if len(n.Inputs) > 0 || !n.Value.Type.valid() {
			return 0, fmt.Errorf("node %q: a constant needs a typed value and no inputs", full)
		}
		slot = c.add(step{id: full, value: n.Value, out: n.Value.Type})
	case op != nil:
		if err := c.check(full, op.In, ins); err != nil {
			return 0, err
		}
		slot = c.add(step{id: full, op: op, inputs: ins, out: op.Out})
	case sub != nil:
		if err := c.check(full, sub.In, ins); err != nil {
			return 0, err
		}
		if slices.Contains(s.subs, sub.Name) {
			return 0, fmt.Errorf("node %q: cyclic subgraph %s -> %s", full, strings.Join(s.subs, " -> "), sub.Name)
		}
		params := map[string]int{}
		for i, p := range sub.In {
			params[p.Name] = ins[i]
		}
		inner, err := c.subScope(full, sub, params, s.subs)
		if err != nil {
			return 0, err
		}
		if slot, err = c.resolve(inner, sub.Output); err != nil {
			return 0, err
		}
	default:
		return 0, fmt.Errorf("node %q: unknown op %q", full, n.Op)
	}
	s.slots[id] = slot
	return slot, nil
}

// check names both ends of an incompatible connection.
func (c *compiler) check(id string, pins []Pin, ins []int) error {
	if len(pins) != len(ins) {
		return fmt.Errorf("node %q: got %d inputs, want %d", id, len(ins), len(pins))
	}
	for i, p := range pins {
		if from := c.steps[ins[i]]; from.out != p.Type {
			return fmt.Errorf("node %q pin %q wants %s, but node %q gives %s", id, p.Name, p.Type, from.id, from.out)
		}
	}
	return nil
}

// Run evaluates the plan once. Values follow Layout.Outputs. Discard them on error.
func (p *Plan) Run(ctx context.Context, seed uint64) ([]Value, error) {
	return p.eval(ctx, seed, nil, nil)
}

// eval runs the plan with consts in place of constant values when given,
// keeping only the points inside windows[i] for step i when given.
func (p *Plan) eval(ctx context.Context, seed uint64, consts []Value, windows []Box) ([]Value, error) {
	vals := make([]Value, len(p.steps))
	var args []Value
	for i, st := range p.steps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c := Context{Seed: seed, node: st.id}
		if windows != nil {
			c.window, c.windowed = windows[i], true
		}
		if st.op == nil {
			vals[i] = st.value
			if consts != nil {
				vals[i] = consts[i]
			}
		} else {
			args = args[:0]
			for _, in := range st.inputs {
				args = append(args, vals[in])
			}
			v, err := st.op.Eval(c, args[:len(args):len(args)])
			if err != nil {
				return nil, fmt.Errorf("node %q: %w", st.id, err)
			}
			if v.Type != st.out {
				return nil, fmt.Errorf("node %q returned %s, want %s", st.id, v.Type, st.out)
			}
			vals[i] = v
		}
		if c.windowed {
			vals[i] = clip(vals[i], c.window)
		}
	}
	out := make([]Value, len(p.outputs))
	for i, slot := range p.outputs {
		out[i] = vals[slot]
	}
	return out, nil
}

func inside(x, z int32, b Box) bool {
	return x >= b.Min[0] && x < b.Max[0] && z >= b.Min[2] && z < b.Max[2]
}

// clip drops points and instances outside the window without touching
// slices that other nodes may share. It counts first, to allocate once, and
// then copies only from the stretch that holds the kept items.
func clip(v Value, w Box) Value {
	switch v.Type {
	case Points:
		n, first := 0, 0
		for i, p := range v.Points {
			if inside(p.X, p.Z, w) {
				if n == 0 {
					first = i
				}
				n++
			}
		}
		if n == len(v.Points) {
			return v
		}
		var keep []Point
		if n > 0 {
			keep = make([]Point, 0, n)
		}
		for i := first; len(keep) < n; i++ {
			if p := v.Points[i]; inside(p.X, p.Z, w) {
				keep = append(keep, p)
			}
		}
		v.Points = keep
	case Instances:
		n, first := 0, 0
		for i, p := range v.Instances {
			if inside(p.X, p.Z, w) {
				if n == 0 {
					first = i
				}
				n++
			}
		}
		if n == len(v.Instances) {
			return v
		}
		var keep []Instance
		if n > 0 {
			keep = make([]Instance, 0, n)
		}
		for i := first; len(keep) < n; i++ {
			if p := v.Instances[i]; inside(p.X, p.Z, w) {
				keep = append(keep, p)
			}
		}
		v.Instances = keep
	}
	return v
}
