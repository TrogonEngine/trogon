package behave

import (
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// Running returns what an agent does: for each action that runs, the names of
// the nodes from the root to it, as in "guard > chase > go_to". There is more
// than one only below a parallel node, and none if the tree ended.
func (t *Tree[G]) Running(s *State) []string {
	if s.Last != Running {
		return nil
	}
	return t.paths(s, 0, "", nil)
}

func (t *Tree[G]) paths(s *State, i int, above string, dst []string) []string {
	path := above + t.nodes[i].label
	if t.nodes[i].kind == action {
		return append(dst, path)
	}
	below := t.running(s, i, nil)
	if len(below) == 0 { // a repeat node between two runs
		return append(dst, path)
	}
	for _, c := range below {
		dst = t.paths(s, c, path+" > ", dst)
	}
	return dst
}

// Dump describes a state for logs, tests and tools: a line for the status, one
// for each running action and one for each entry of the blackboard.
func (t *Tree[G]) Dump(s *State) string {
	var b strings.Builder
	fmt.Fprintln(&b, s.Last)
	for _, path := range t.Running(s) {
		fmt.Fprintln(&b, " ", path)
	}
	for i, v := range s.Board {
		fmt.Fprintf(&b, "  $%s = %s\n", t.board.names[i], show(v))
	}
	return b.String()
}

func show(v core.Value) string {
	switch v.Kind() {
	case core.KindBool:
		return fmt.Sprint(v.Bool())
	case core.KindInt:
		return fmt.Sprint(v.Int())
	case core.KindFloat64:
		return fmt.Sprint(v.Float64())
	case core.KindVec3:
		return fmt.Sprint(v.Vec3())
	}
	return v.UUID().String()
}
