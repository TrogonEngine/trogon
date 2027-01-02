package behave

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// State is what one agent remembers of a [Tree]. It is plain data: a game
// copies, hashes and saves it between ticks. Start with [Tree.NewState].
type State struct {
	Tree   uint64 // the Tree.ID it belongs to
	Seed   uint64 // of its random numbers
	Draws  uint64 // how many generators it has handed out
	Last   Status // of the tree after the last tick
	Memory []int64
	Board  []core.Value
}

// Get returns an entry of the blackboard.
func (s *State) Get[T Data](k Key[T]) T { return fromValue[T](s.Board[k.at]) }

// Set changes an entry of the blackboard.
func (s *State) Set[T Data](k Key[T], v T) { s.Board[k.at] = toValue(v) }

// CopyFrom makes s equal to src, reusing its memory: a checkpoint that is
// taken again allocates nothing.
func (s *State) CopyFrom(src *State) {
	memory, board := append(s.Memory[:0], src.Memory...), append(s.Board[:0], src.Board...)
	*s = *src
	s.Memory, s.Board = memory, board
}

// Hash feeds the state to h.
func (s *State) Hash(h *core.StateHasher) {
	h.Uint64(s.Tree)
	h.Uint64(s.Seed)
	h.Uint64(s.Draws)
	h.Uint64(uint64(s.Last))
	for _, m := range s.Memory {
		h.Int64(m)
	}
	for _, v := range s.Board {
		h.Value(v)
	}
}

// AppendBinary appends the state for a save. [Tree.Load] reads it.
func (s *State) AppendBinary(dst []byte) ([]byte, error) {
	id := core.FieldID(0)
	add := func(v core.Value) {
		id++
		dst = core.AppendField(dst, id, v)
	}
	for _, v := range [...]uint64{s.Tree, s.Seed, s.Draws, uint64(s.Last)} {
		add(core.UintValue(v))
	}
	for _, m := range s.Memory {
		add(core.IntValue(m))
	}
	for _, v := range s.Board {
		add(v)
	}
	return dst, nil
}

// MarshalBinary is AppendBinary to a new slice.
func (s *State) MarshalBinary() ([]byte, error) { return s.AppendBinary(nil) }

// ErrTree reports a saved state of another tree, or of this one before it was
// changed. The agent then needs a new state.
var ErrTree = errors.New("behave: the state belongs to another tree")

// Load reads a state that [State.AppendBinary] wrote for this tree. It refuses
// data that no Step could have left behind.
func (t *Tree[G]) Load(data []byte) (State, error) {
	var head [4]uint64
	s := State{Memory: make([]int64, 0, t.cells), Board: make([]core.Value, 0, len(t.board.start))}
	d := core.NewFieldDecoder(data)
	n := 0
	for ; d.Next(); n++ {
		v, want := d.Value(), core.KindUint
		at := n - len(head) - t.cells
		switch {
		case int(d.Field()) != n+1 || at >= len(t.board.start):
			return State{}, ErrTree
		case at >= 0:
			want = t.board.start[at].Kind()
		case n >= len(head):
			want = core.KindInt
		}
		switch {
		case v.Kind() != want:
			return State{}, ErrTree
		case at >= 0:
			s.Board = append(s.Board, v)
		case n >= len(head):
			s.Memory = append(s.Memory, v.Int())
		default:
			head[n] = v.Uint()
		}
	}
	if err := d.Err(); err != nil {
		return State{}, fmt.Errorf("behave: load a state: %w", err)
	}
	if n != len(head)+t.cells+len(t.board.start) || head[0] != t.id {
		return State{}, ErrTree
	}
	if head[3] > uint64(Running) {
		return State{}, fmt.Errorf("behave: load a state: status %d", head[3])
	}
	s.Tree, s.Seed, s.Draws, s.Last = head[0], head[1], head[2], Status(head[3])
	if s.Last == Running {
		if err := t.check(&s, 0); err != nil {
			return State{}, err
		}
	}
	return s, nil
}

// check verifies what Step relies on along the running branches.
func (t *Tree[G]) check(s *State, i int) error {
	n := &t.nodes[i]
	m := s.Memory[n.at:]
	switch n.kind {
	case sequence, selector, random:
		if m[0] < 0 || m[0] >= int64(len(n.sub)) {
			return fmt.Errorf("behave: load a state: %s has no child %d", n.label, m[0])
		}
	case parallel:
		if all := uint64(1)<<len(n.sub) - 1; uint64(m[0])&^all != 0 || m[1]&^m[0] != 0 || uint64(m[0]) == all {
			return fmt.Errorf("behave: load a state: %s has impossible children", n.label)
		}
	case repeat:
		if m[0] < 0 || m[1] < 0 || m[1] > 1 {
			return fmt.Errorf("behave: load a state: %s has an impossible count", n.label)
		}
	case condition:
		return fmt.Errorf("behave: load a state: condition %s is running", n.label)
	}
	for _, c := range t.running(s, i, nil) {
		if err := t.check(s, c); err != nil {
			return err
		}
	}
	return nil
}

// running appends the children of a running node that run too.
func (t *Tree[G]) running(s *State, i int, dst []int) []int {
	n := &t.nodes[i]
	switch n.kind {
	case sequence, selector, random:
		return append(dst, n.sub[s.Memory[n.at]])
	case parallel:
		for k, c := range n.sub {
			if s.Memory[n.at]&(1<<k) == 0 {
				dst = append(dst, c)
			}
		}
		return dst
	case repeat:
		if s.Memory[n.at+1] != 0 {
			return dst
		}
	}
	return append(dst, n.sub...)
}

// NewState returns the state of an agent that has not started. Two agents
// with the same seed and ID draw the same random numbers.
func (t *Tree[G]) NewState(seed uint64, agent uuid.UUID) State {
	r := core.NewRand(seed, 0, core.SystemKey("ai.behave"), agent)
	return State{Tree: t.id, Seed: r.Uint64(), Memory: make([]int64, t.cells), Board: slices.Clone(t.board.start)}
}
