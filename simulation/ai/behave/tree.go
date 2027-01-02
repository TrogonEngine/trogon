package behave

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// Limits of a Spec.
const (
	MaxNodes    = 4096
	MaxDepth    = 64
	MaxParallel = 63 // children of a parallel node
	MaxTicks    = 1 << 40
)

type kind uint8

const (
	sequence kind = iota
	selector
	parallel
	random
	invert
	repeat
	cooldown
	limit
	guard
	action
	condition
)

// node is a compiled [Node]. Its state is at Memory[at:]:
//
//	sequence, selector, random   the child that runs
//	parallel                     bits of the children that ended, and of those that succeeded
//	repeat                       how often the child succeeded, and 1 between two runs
//	cooldown                     the tick from which it may start
//	limit, action                the tick in which it started
type node[G any] struct {
	kind   kind
	at     int
	sub    []int
	label  string
	number int64 // Ticks, Times or Need
	sums   []float64

	when      int // guard
	interrupt bool
	watched   bool // a selector with a child that interrupts

	task Task[G]
	test func(Tick[G]) bool
}

// Tree is a compiled [Spec]. It never changes, so all agents and goroutines
// can share it.
type Tree[G any] struct {
	id    uint64
	nodes []node[G]
	cells int
	board layout
}

// ID identifies the tree by its content: a tree compiled from the same Spec
// has the same one.
func (t *Tree[G]) ID() uint64 { return t.id }

// Key returns the key of a blackboard entry, for a game to read and write.
func (t *Tree[G]) Key[T Data](name string) (Key[T], error) {
	at, err := t.board.find(name, kindOf[T]())
	if err != nil {
		return Key[T]{}, fmt.Errorf("behave: %w", err)
	}
	return Key[T]{at}, nil
}

// Compile checks the whole of a Spec and binds it to a library. The error
// joins an [Error] for each fault.
func (s Spec) Compile[G any](lib *Library[G]) (*Tree[G], error) {
	c := compiler[G]{lib: lib, file: s.File, tree: &Tree[G]{}}
	c.board(s.Board)
	c.add(s.Root, "root", 1, nil, false)
	if len(c.errs) > 0 {
		return nil, errors.Join(c.errs...)
	}
	text, err := json.Marshal(s, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("behave: %w", err)
	}
	h := core.NewStateHasher(0)
	h.String(string(text))
	c.tree.id = h.Sum64()
	return c.tree, nil
}

type compiler[G any] struct {
	lib  *Library[G]
	file string
	tree *Tree[G]
	errs []error
}

func (c *compiler[G]) fail(where, format string, args ...any) {
	c.errs = append(c.errs, &Error{File: c.file, Node: where, Reason: fmt.Sprintf(format, args...)})
}

func (c *compiler[G]) board(entries []Entry) {
	b := &c.tree.board
	for i, e := range entries {
		where := fmt.Sprintf("board[%d] (%s)", i, e.Name)
		start, ok := zeroOf(e.Type)
		switch {
		case e.Name == "" || slices.Contains(b.names, e.Name):
			c.fail(where, "an entry needs a name of its own")
		case !ok:
			c.fail(where, "type %q must be bool, int, float, point or entity", e.Type)
		case e.Value != nil:
			v, err := convert(e.Value, start.Kind())
			if err != nil {
				c.fail(where, "%v", err)
			}
			start = v
		}
		b.names, b.start = append(b.names, e.Name), append(b.start, start)
	}
}

// uses says which fields a type of node reads and how many children it has.
func uses() map[string]use {
	return map[string]use{
		TypeSequence:  {kind: sequence, children: MaxNodes, cells: 1},
		TypeSelector:  {kind: selector, children: MaxNodes, cells: 1},
		TypeParallel:  {kind: parallel, children: MaxParallel, cells: 2, need: true},
		TypeRandom:    {kind: random, children: MaxNodes, cells: 1},
		TypeInvert:    {kind: invert, children: 1},
		TypeRepeat:    {kind: repeat, children: 1, cells: 2, times: true},
		TypeCooldown:  {kind: cooldown, children: 1, cells: 1, ticks: true},
		TypeLimit:     {kind: limit, children: 1, cells: 1, ticks: true},
		TypeGuard:     {kind: guard, children: 1, when: true},
		TypeAction:    {kind: action, cells: 1, run: true},
		TypeCondition: {kind: condition, run: true},
	}
}

type use struct {
	kind                          kind
	children, cells               int
	need, times, ticks, when, run bool
}

// add compiles n and what is below it, and returns its index. The parent is
// nil for the root. Within the When of a guard, test is set.
func (c *compiler[G]) add(n Node, path string, depth int, parent *Node, test bool) int {
	t := c.tree
	i := len(t.nodes)
	label := n.Name
	if label == "" {
		label = n.Run
	}
	if label == "" {
		label = n.Type
	}
	where := path
	if label != "" {
		where += " (" + label + ")"
	}
	t.nodes = append(t.nodes, node[G]{label: label, at: t.cells})
	if depth > MaxDepth || i >= MaxNodes {
		if i <= MaxNodes {
			c.fail(where, "a tree has at most %d nodes, %d deep", MaxNodes, MaxDepth)
		}
		return i
	}
	u, ok := uses()[n.Type]
	if !ok {
		c.fail(where, "unknown type %q; the types are %s", n.Type, list(slices.Sorted(maps.Keys(uses()))))
		return i
	}
	if test && u.kind != sequence && u.kind != selector && u.kind != invert && u.kind != condition {
		c.fail(where, "when takes only condition, sequence, selector and invert nodes")
		return i
	}
	t.cells += u.cells
	out := node[G]{kind: u.kind, label: label, at: t.nodes[i].at, interrupt: n.Interrupt}

	for _, f := range [...]struct {
		name      string
		set, read bool
	}{
		{"run", n.Run != "", u.run}, {"with", n.With != nil, u.run}, {"when", n.When != nil, u.when}, {"interrupt", n.Interrupt, u.when},
		{"ticks", n.Ticks != 0, u.ticks}, {"times", n.Times != 0, u.times}, {"need", n.Need != 0, u.need},
		{"weight", n.Weight != 0, parent != nil && parent.Type == TypeRandom},
	} {
		if f.set && !f.read {
			c.fail(where, "%s does not apply here", f.name)
		}
	}
	switch {
	case u.children == 0 && len(n.Children) > 0:
		c.fail(where, "a node of type %s has no children", n.Type)
	case u.children == 1 && len(n.Children) != 1:
		c.fail(where, "a node of type %s needs one child, not %d", n.Type, len(n.Children))
	case u.children > 1 && (len(n.Children) == 0 || len(n.Children) > u.children):
		c.fail(where, "a node of type %s needs 1 to %d children, not %d", n.Type, u.children, len(n.Children))
	}
	switch u.kind {
	case parallel:
		if n.Need < 0 || n.Need > len(n.Children) {
			c.fail(where, "need is %d of %d children", n.Need, len(n.Children))
		}
		if out.number = int64(n.Need); n.Need == 0 {
			out.number = int64(len(n.Children))
		}
	case repeat:
		if out.number = int64(n.Times); n.Times < 0 {
			c.fail(where, "times is %d", n.Times)
		}
	case cooldown, limit:
		if out.number = int64(n.Ticks); n.Ticks < 1 || n.Ticks > MaxTicks {
			c.fail(where, "ticks must be at least 1, not %d", n.Ticks)
		}
	case random:
		sum := 0.0
		for k, child := range n.Children {
			w := child.Weight
			if w == 0 {
				w = 1
			}
			if !(w > 0 && w <= 1e6) {
				c.fail(fmt.Sprintf("%s.children[%d]", path, k), "weight %v is not between 0 and 1e6", w)
			}
			sum += w
			out.sums = append(out.sums, sum)
		}
	case guard:
		if n.When == nil {
			c.fail(where, "a guard needs when")
		} else {
			out.when = c.add(*n.When, path+".when", depth+1, &n, true)
		}
		if n.Interrupt && (parent == nil || parent.Type != TypeSelector) {
			c.fail(where, "only a child of a selector can interrupt")
		}
	case action, condition:
		c.bind(&out, n, where)
	}
	for k, child := range n.Children {
		out.watched = out.watched || u.kind == selector && k < len(n.Children)-1 && child.Interrupt
		out.sub = append(out.sub, c.add(child, fmt.Sprintf("%s.children[%d]", path, k), depth+1, &n, test))
	}
	t.nodes[i] = out
	return i
}

func (c *compiler[G]) bind(out *node[G], n Node, where string) {
	args := Args{with: n.With, board: &c.tree.board, fail: func(reason string) { c.fail(where, "%s", reason) }}
	if n.Type == TypeAction {
		bind, ok := c.lib.actions[n.Run]
		if !ok {
			c.fail(where, "no action %q; the library has %s", n.Run, list(slices.Sorted(maps.Keys(c.lib.actions))))
			return
		}
		if out.task = bind(&args); out.task.Run == nil {
			c.fail(where, "action %q has no Run", n.Run)
		}
	} else {
		bind, ok := c.lib.conditions[n.Run]
		if !ok {
			c.fail(where, "no condition %q; the library has %s", n.Run, list(slices.Sorted(maps.Keys(c.lib.conditions))))
			return
		}
		out.test = bind(&args)
	}
	args.finish()
}
