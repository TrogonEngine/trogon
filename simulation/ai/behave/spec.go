// Package behave runs behaviour trees: what an agent does now, and why.
//
// A [Spec] is a tree of nodes over a typed blackboard, written in Go or as a
// JSON file ([Parse]). [Spec.Compile] binds it to the actions and conditions
// that a game registered in a [Library] and returns a [Tree], which any number
// of agents and goroutines share. Each agent has a [State] of its own: plain
// data to copy, hash and save. [Tree.Step] advances one agent by one tick. It
// allocates nothing and gives the same result on every processor, if the
// game's functions do.
//
//god3:sim
package behave

import (
	"encoding/json/v2"
	"fmt"
	"strings"
)

// The types of [Node].
const (
	// TypeSequence runs its children in order until one fails.
	TypeSequence = "sequence"
	// TypeSelector runs its children in order until one succeeds.
	TypeSelector = "selector"
	// TypeParallel runs all its children in every tick. It succeeds once Need
	// of them did, and fails once too many failed for that. It then stops
	// those that still run.
	TypeParallel = "parallel"
	// TypeRandom runs one child, drawn by Weight each time it starts.
	TypeRandom = "random"
	// TypeInvert swaps success and failure of its child.
	TypeInvert = "invert"
	// TypeRepeat runs its child again after each success, from the next tick,
	// until it has succeeded Times times. It fails when the child does.
	TypeRepeat = "repeat"
	// TypeCooldown fails for Ticks after its child ended or was stopped.
	TypeCooldown = "cooldown"
	// TypeLimit stops its child and fails if it still runs after Ticks.
	TypeLimit = "limit"
	// TypeGuard runs its child only while When holds: it tests When in every
	// tick, and stops the child and fails once it does not. With Interrupt it
	// also takes over from a later child of the selector it is in.
	TypeGuard = "guard"
	// TypeAction and TypeCondition call what a [Library] has under Run.
	TypeAction    = "action"
	TypeCondition = "condition"
)

// Node is one node of a [Spec]. Type says which of the fields it uses; the
// others stay zero. The functions of this package, such as [Sequence], fill in
// the right ones.
type Node struct {
	Type string `json:"type"`
	// Name is what errors and dumps call the node, instead of Run or Type.
	Name string `json:"name,omitzero"`

	Run  string `json:"run,omitzero"`  // action, condition: its registered name
	With With   `json:"with,omitzero"` // action, condition: its arguments

	// When is a condition, or conditions joined by sequence, selector and
	// invert nodes, which here mean and, or and not.
	When      *Node `json:"when,omitzero"`      // guard
	Interrupt bool  `json:"interrupt,omitzero"` // guard, as a child of a selector

	Ticks  int     `json:"ticks,omitzero"`  // cooldown, limit
	Times  int     `json:"times,omitzero"`  // repeat; 0 is without end
	Need   int     `json:"need,omitzero"`   // parallel; 0 is all
	Weight float64 `json:"weight,omitzero"` // any child of a random node; 0 is 1

	Children []Node `json:"children,omitzero"`
}

// With holds arguments by name. A value is a bool, a number, a point (an
// mgl32.Vec3, or three numbers in JSON), an entity (a uuid.UUID, or its text)
// or the name of a blackboard entry after a dollar sign, as in "$target".
type With map[string]any

// Entry declares one value of the blackboard.
type Entry struct {
	Name string `json:"name"`
	// Type is bool, int, float, point or entity.
	Type string `json:"type"`
	// Value is what a new state holds, zero if absent.
	Value any `json:"value,omitzero"`
}

// Spec is a behaviour tree as written. Compile it to run it.
type Spec struct {
	Board []Entry `json:"board,omitzero"`
	Root  Node    `json:"root"`

	// File is the name that errors give; Parse sets it.
	File string `json:"-"`
}

// Parse reads a Spec from JSON. The file is only for errors, which name it.
func Parse(file string, data []byte) (Spec, error) {
	var s Spec
	if err := json.Unmarshal(data, &s, json.RejectUnknownMembers(true)); err != nil {
		return Spec{}, fmt.Errorf("%s: %w", file, err)
	}
	s.File = file
	return s, nil
}

// Error is one fault in a Spec. [Spec.Compile] reports all it finds, joined
// with errors.Join.
type Error struct {
	File   string // of the Spec, if any
	Node   string // such as "root.children[1].when (sees)", or a board entry
	Reason string
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.File != "" {
		b.WriteString(e.File + ": ")
	}
	return b.String() + e.Node + ": " + e.Reason
}

// Sequence returns a [TypeSequence] node.
func Sequence(children ...Node) Node { return Node{Type: TypeSequence, Children: children} }

// Selector returns a [TypeSelector] node.
func Selector(children ...Node) Node { return Node{Type: TypeSelector, Children: children} }

// Parallel returns a [TypeParallel] node. A need of 0 is all children.
func Parallel(need int, children ...Node) Node {
	return Node{Type: TypeParallel, Need: need, Children: children}
}

// Random returns a [TypeRandom] node. See [Node.Weighing].
func Random(children ...Node) Node { return Node{Type: TypeRandom, Children: children} }

// Invert returns a [TypeInvert] node.
func Invert(child Node) Node { return Node{Type: TypeInvert, Children: []Node{child}} }

// Repeat returns a [TypeRepeat] node. 0 times is without end.
func Repeat(times int, child Node) Node {
	return Node{Type: TypeRepeat, Times: times, Children: []Node{child}}
}

// Cooldown returns a [TypeCooldown] node.
func Cooldown(ticks int, child Node) Node {
	return Node{Type: TypeCooldown, Ticks: ticks, Children: []Node{child}}
}

// Limit returns a [TypeLimit] node.
func Limit(ticks int, child Node) Node {
	return Node{Type: TypeLimit, Ticks: ticks, Children: []Node{child}}
}

// Guard returns a [TypeGuard] node.
func Guard(when, child Node) Node {
	return Node{Type: TypeGuard, When: &when, Children: []Node{child}}
}

// Interrupt returns a [TypeGuard] node with Interrupt set.
func Interrupt(when, child Node) Node {
	return Node{Type: TypeGuard, When: &when, Interrupt: true, Children: []Node{child}}
}

// Do returns a [TypeAction] node. At most one With is used.
func Do(action string, with ...With) Node { return leaf(TypeAction, action, with) }

// If returns a [TypeCondition] node. At most one With is used.
func If(condition string, with ...With) Node { return leaf(TypeCondition, condition, with) }

func leaf(kind, run string, with []With) Node {
	n := Node{Type: kind, Run: run}
	if len(with) > 0 {
		n.With = with[0]
	}
	return n
}

// Named returns n with a name for errors and dumps.
func (n Node) Named(name string) Node { n.Name = name; return n }

// Weighing returns n with its weight in a random node.
func (n Node) Weighing(weight float64) Node { n.Weight = weight; return n }
