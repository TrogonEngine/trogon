//god3:sim

package flat

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Step advances the space by dt seconds. It moves the bodies, which push
// and are pushed, then carries and pushes characters with the kinematic
// colliders that moved and the bodies they stand on, moves each by its
// velocity, and finds trigger overlaps. Characters move one after the other
// by ID, each an obstacle to the rest, and their fields change in place. One
// that is not in the list any more leaves the space.
//
// It fails, and changes nothing, when dt is not positive or a character is
// malformed. Once the lists have grown it allocates nothing.
func (s *Space) Step(dt float32, characters []Character) error {
	if err := s.list(dt, characters); err != nil {
		return err
	}
	s.crushed = s.crushed[:0]
	s.path = s.path[:0]
	slices.SortFunc(s.moved, s.compare)
	for k, i := range s.moved {
		s.items[i].rank = k
	}
	if s.dyn != nil {
		s.simulate(float64(dt), characters)
	}
	for _, k := range s.order {
		c := &characters[k]
		i := s.byID[c.ID]
		it := &s.items[i]
		first := len(s.path)
		s.path = append(s.path, it.pos)
		m := mover{s: s, c: c, self: i, hull: &it.hull, pos: it.pos, dt: float64(dt)}
		m.run()
		it.Position = c.Position
		it.pos = wide(c.Position)
		s.path = append(s.path, it.pos)
		it.path = [2]int{first, len(s.path)}
		s.reinsert(i)
	}
	s.triggers()
	for _, i := range s.moved {
		it := &s.items[i]
		it.prior, it.was, it.moved = it.pos, it.angle, false
	}
	s.moved = s.moved[:0]
	if s.dyn != nil {
		s.settle()
	}
	return nil
}

func (s *Space) compare(a, b int32) int { return s.items[a].ID.Compare(s.items[b].ID) }

// list checks the characters and brings them into the space.
func (s *Space) list(dt float32, characters []Character) error {
	if !(dt > 0 && dt <= 3600) {
		return fmt.Errorf("flat: a step takes from 0 to 3600 seconds, not %v", dt)
	}
	s.order = s.order[:0]
	for k := range characters {
		c := &characters[k]
		if err := c.check(dt); err != nil {
			return err
		}
		if i, ok := s.byID[c.ID]; ok && !s.items[i].character {
			if s.items[i].body > 0 {
				return fmt.Errorf("flat: character %s: a body has that ID", c.ID)
			}
			return fmt.Errorf("flat: character %s: a collider has that ID", c.ID)
		}
		s.order = append(s.order, int32(k))
	}
	slices.SortFunc(s.order, func(a, b int32) int { return characters[a].ID.Compare(characters[b].ID) })
	for k := 1; k < len(s.order); k++ {
		if id := characters[s.order[k]].ID; id == characters[s.order[k-1]].ID {
			return fmt.Errorf("flat: character %s is listed twice", id)
		}
	}

	s.steps++
	for k := range characters {
		if i, ok := s.byID[characters[k].ID]; ok {
			s.items[i].seen = s.steps
		}
	}
	for _, i := range s.chars {
		if s.items[i].seen != s.steps {
			s.drop(i)
		}
	}
	s.chars = s.chars[:0]
	for _, k := range s.order {
		c := &characters[k]
		i, ok := s.byID[c.ID]
		if !ok {
			i = s.insert(Collider{ID: c.ID, Shape: c.Shape, Position: c.Position, Motion: Kinematic})
			s.items[i].character, s.items[i].seen = true, s.steps
		}
		it := &s.items[i]
		it.Layer = c.Layer
		if it.Shape != c.Shape || it.Position != c.Position {
			it.Shape, it.Position = c.Shape, c.Position
			it.pose()
			s.reinsert(i)
		}
		s.chars = append(s.chars, i)
	}
	return nil
}

// Events returns the trigger events of the last step, sorted by trigger ID
// then other ID. Something that crosses a trigger within one step enters
// it in that step and exits in the next. The next step reuses the slice.
func (s *Space) Events() []physics.TriggerEvent { return s.events }

// Crushed returns the pushes of the last step that a second solid
// blocked, by character then pusher. The character is left inside the
// pusher, not inside the obstacle. The next step reuses the slice.
func (s *Space) Crushed() []physics.Crushed { return s.crushed }

// triggers finds this step's trigger overlaps and turns the difference
// from the last step's into events.
func (s *Space) triggers() {
	s.prev, s.pairs = s.pairs, s.prev[:0]
	// The tree holds the whole way of the triggers that moved, for those that
	// cross it on theirs.
	for _, i := range s.moved {
		if s.items[i].Trigger {
			s.stretch(i)
		}
	}
	for _, i := range s.chars {
		s.entered(i, s.path[s.items[i].path[0]:s.items[i].path[1]])
	}
	for _, i := range s.solid {
		it := &s.items[i]
		s.entered(i, []vec{it.prior, it.pos})
	}
	if s.dyn != nil {
		s.sense()
	}
	// A trigger that moves over a sleeping body is found from its side.
	for _, i := range s.moved {
		if s.items[i].Trigger {
			s.swept(i)
			s.reinsert(i)
		}
	}
	slices.SortFunc(s.pairs, pair.compare)
	s.pairs = slices.Compact(s.pairs)

	s.events = s.events[:0]
	i, j := 0, 0
	for i < len(s.pairs) || j < len(s.prev) {
		c := 0
		switch {
		case i == len(s.pairs):
			c = 1
		case j == len(s.prev):
			c = -1
		default:
			c = s.pairs[i].compare(s.prev[j])
		}
		switch {
		case c < 0:
			s.event(s.pairs[i], physics.TriggerEnter)
			i++
		case c > 0:
			s.event(s.prev[j], physics.TriggerExit)
			j++
		default:
			s.event(s.pairs[i], physics.TriggerStay)
			i, j = i+1, j+1
		}
	}
}

func (a pair) compare(b pair) int {
	if c := a.trigger.Compare(b.trigger); c != 0 {
		return c
	}
	return a.other.Compare(b.other)
}

func (s *Space) event(p pair, phase physics.TriggerPhase) {
	s.events = append(s.events, physics.TriggerEvent{Trigger: p.trigger, Other: p.other, Phase: phase})
}

// entered records the triggers that item i is in, and those it was not in
// before but crossed along its path.
func (s *Space) entered(i int32, path []vec) {
	it := &s.items[i]
	lo, hi := path[0], path[0]
	for _, p := range path {
		lo, hi = vmin(lo, p), vmax(hi, p)
	}
	var w walk
	w.over(&s.tree, add(lo, it.hull.lo), add(hi, it.hull.hi))
	for t, ok := w.next(); ok; t, ok = w.next() {
		if tr := &s.items[t]; tr.Trigger && tr.Mask&it.Layer != 0 {
			s.enter(tr, it, path)
		}
	}
}

// stretch makes the leaf of item i hold its way in this step.
func (s *Space) stretch(i int32) {
	it := &s.items[i]
	lo, hi := add(vmin(it.prior, it.pos), it.hull.lo), add(vmax(it.prior, it.pos), it.hull.hi)
	if n := s.tree.at(it.leaf); n.lo[0] > lo[0] || n.lo[1] > lo[1] || n.hi[0] < hi[0] || n.hi[1] < hi[1] {
		s.tree.remove(it.leaf)
		it.leaf = s.tree.insert(i, lo, hi)
	}
}

// swept records what moving trigger i passed over.
func (s *Space) swept(i int32) {
	tr := &s.items[i]
	var w walk
	w.over(&s.tree, add(vmin(tr.prior, tr.pos), tr.hull.lo), add(vmax(tr.prior, tr.pos), tr.hull.hi))
	for o, ok := w.next(); ok; o, ok = w.next() {
		it := &s.items[o]
		if it.Trigger || it.Motion != Kinematic || tr.Mask&it.Layer == 0 {
			continue
		}
		path := [2]vec{it.prior, it.pos}
		if it.character {
			path[0] = s.path[it.path[0]]
		}
		s.enter(tr, it, path[:])
	}
}

func (s *Space) enter(tr, it *item, path []vec) {
	p := pair{tr.ID, it.ID}
	if overlap(&tr.hull, tr.pos, &it.hull, it.pos) {
		s.pairs = append(s.pairs, p)
		return
	}
	if _, was := slices.BinarySearchFunc(s.prev, p, pair.compare); was {
		return
	}
	if tr.moved { // the straight way between the two, in the trigger's frame
		d, l := normalize(sub(sub(it.pos, path[0]), sub(tr.pos, tr.prior)))
		if s.crossed(tr, tr.prior, it, path[0], d, l) {
			s.pairs = append(s.pairs, p)
		}
		return
	}
	for k := 1; k < len(path); k++ {
		d, l := normalize(sub(path[k], path[k-1]))
		if s.crossed(tr, tr.pos, it, path[k-1], d, l) {
			s.pairs = append(s.pairs, p)
			return
		}
	}
}

func (s *Space) crossed(tr *item, at vec, it *item, from, d vec, l float64) bool {
	if l == 0 {
		return false
	}
	var p poly
	p.between(&tr.hull, at, &it.hull, from)
	return p.cast(d, l, 0, graze).hit
}
