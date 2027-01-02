//god3:sim

// Package flat is 2D physics on the XY plane, for side-view and top-down
// games: convex shapes, casts and overlaps, trigger events, a character
// controller, and rigid bodies with joints. Gameplay sets the velocities of
// characters, gravity included, and moves platforms; a [Body] falls,
// bounces, stacks and sleeps by itself.
//
// It is a library, not a plugin. The caller owns a [Space] and a slice of
// [Character] values, and calls [Space.Step] once per tick. Filters, masks
// and events are those of contracts/physics, so are the query rules.
//
// Units are metres, kilograms, seconds and radians. +X is right, +Y is up
// and a positive rotation turns counterclockwise. Keep a world within about
// 8 km of its origin, where a float32 still resolves a millimetre.
//
// # Determinism
//
// The same calls give the same bits. Colliders, bodies and joints may be
// added in any order, and characters listed in any order: results depend on
// their IDs only.
package flat

import (
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// skin is the gap kept between a character and what it touches.
const skin = 0.005

// Motion says who moves a collider.
type Motion uint8

// Collider motions.
const (
	// Static is level geometry. It may still be moved: it is then simply
	// elsewhere, and carries and pushes nothing on the way.
	Static Motion = iota
	// Kinematic is moved by gameplay: doors, lifts, platforms. The next
	// step carries and pushes characters and bodies along the whole way.
	Kinematic
)

// Collider is a shape in a [Space]. Start from [DefaultCollider]: one
// whose Layer is 0 is seen by nothing.
type Collider struct {
	ID       uuid.UUID // unique in the space, and not zero
	Shape    Shape
	Position mgl32.Vec2
	Rotation float32
	Motion   Motion
	// Trigger makes the collider report overlaps instead of blocking.
	Trigger bool
	// OneWay makes the collider block characters and bodies only from
	// above: on surfaces that face within 60 degrees of its own +Y, and only
	// what is not already inside. Queries see it from all sides.
	OneWay bool
	// Layer is the layers the collider is on; queries, characters and
	// bodies whose mask shares a bit with it see it.
	Layer uint32
	// Mask is, for a trigger, the layers of the characters, bodies and
	// kinematic colliders it reports.
	Mask uint32
}

// DefaultCollider is a new Collider: a static 1 m box on layer 1.
func DefaultCollider() Collider {
	return Collider{Shape: Box(mgl32.Vec2{0.5, 0.5}), Layer: 1, Mask: physics.AllLayers}
}

// item is a collider, a character or a body in a space.
type item struct {
	Collider
	hull       hull
	pos, prior vec // now, and at the end of the last step
	angle      float64
	was        float64 // the angle at the end of the last step
	up         vec     // a one-way collider's +Y
	leaf       int32
	body       int32 // 1-based into dynamics.bodies, or 0
	used       bool
	character  bool
	moved      bool   // a kinematic collider that moved since the last step, or a body in this one
	rank       int    // its place among those that moved, by ID
	seen       uint64 // the last step that listed this character
	path       [2]int // a character's points of the step, in Space.path
}

// Space holds colliders and answers queries. The zero Space is empty and
// ready to use. Use it from one goroutine, and [Space.Clone] it instead of
// copying it.
type Space struct {
	items []item
	free  []int32
	byID  map[uuid.UUID]int32
	tree  tree
	moved []int32 // kinematic colliders that moved since the last step
	solid []int32 // kinematic, not trigger: what triggers report besides characters and bodies
	chars []int32 // characters of the last step, by ID
	dyn   *dynamics

	sensors int // how many colliders are triggers

	steps       uint64
	order       []int32 // step scratch: indices into the caller's characters
	path        []vec
	pairs, prev []pair
	events      []physics.TriggerEvent
	crushed     []physics.Crushed
}

type pair struct{ trigger, other uuid.UUID }

// Len returns the number of colliders, without characters and bodies.
func (s *Space) Len() int {
	n := len(s.byID) - len(s.chars)
	if s.dyn != nil {
		n -= len(s.dyn.bodies)
	}
	return n
}

// Add puts a collider in the space. It fails, and changes nothing, when
// the collider is malformed or its ID is taken.
func (s *Space) Add(c Collider) error {
	if err := c.check(); err != nil {
		return err
	}
	if _, ok := s.byID[c.ID]; ok {
		return fmt.Errorf("flat: collider %s: the ID is taken", c.ID)
	}
	i := s.insert(c)
	if c.Motion == Kinematic && !c.Trigger {
		s.solid = append(s.solid, i)
	}
	if c.Trigger {
		s.sensors++
	}
	s.disturb(i)
	return nil
}

func (c *Collider) check() error {
	if c.ID == (uuid.UUID{}) {
		return fmt.Errorf("flat: collider at %v has no ID", c.Position)
	}
	if err := c.Shape.checkSolid(); err != nil {
		return fmt.Errorf("flat: collider %s: %w", c.ID, err)
	}
	if err := checkPose(c.Position, c.Rotation); err != nil {
		return fmt.Errorf("flat: collider %s: %w", c.ID, err)
	}
	if c.Motion > Kinematic {
		return fmt.Errorf("flat: collider %s: unknown motion %d", c.ID, c.Motion)
	}
	if c.Trigger && c.OneWay {
		return fmt.Errorf("flat: collider %s: a trigger blocks nothing, so it cannot be one-way", c.ID)
	}
	return nil
}

func checkPose(pos mgl32.Vec2, rot float32) error {
	if !inRange(pos) {
		return fmt.Errorf("position %v is not finite and within %v", pos, maxCoord)
	}
	if !(math.Abs(float64(rot)) <= maxCoord) {
		return fmt.Errorf("rotation %v is not finite and within %v", rot, maxCoord)
	}
	return nil
}

// insert stores a checked collider or character.
func (s *Space) insert(c Collider) int32 {
	var i int32
	if n := len(s.free); n > 0 {
		i, s.free = s.free[n-1], s.free[:n-1]
	} else {
		i = int32(len(s.items))
		s.items = append(s.items, item{})
	}
	it := &s.items[i]
	*it = item{Collider: c, used: true}
	it.pose()
	it.prior, it.was = it.pos, it.angle
	it.leaf = s.tree.insert(i, add(it.pos, it.hull.lo), add(it.pos, it.hull.hi))
	if s.byID == nil {
		s.byID = map[uuid.UUID]int32{}
	}
	s.byID[c.ID] = i
	return i
}

// pose derives the working pose and hull from the Collider.
func (it *item) pose() {
	it.pos, it.angle = wide(it.Position), float64(it.Rotation)
	rot := rotate(it.angle)
	it.hull.place(&it.Shape, rot)
	it.up = rot.apply(vec{0, 1})
}

// drop removes item i.
func (s *Space) drop(i int32) {
	it := &s.items[i]
	s.tree.remove(it.leaf)
	delete(s.byID, it.ID)
	*it = item{}
	s.free = append(s.free, i)
}

// Remove takes a collider or a body out of the space, with the joints that
// hold on to it, and reports whether it was there. Triggers it was in and
// bodies it touched report an exit at the next step.
func (s *Space) Remove(id uuid.UUID) bool {
	if b := s.find(id); b != nil {
		s.removeBody(b.item)
		return true
	}
	i, ok := s.collider(id)
	if !ok {
		return false
	}
	is := func(j int32) bool { return j == i }
	s.moved = slices.DeleteFunc(s.moved, is)
	s.solid = slices.DeleteFunc(s.solid, is)
	if s.items[i].Trigger {
		s.sensors--
	}
	s.disturb(i)
	s.unjoin(i)
	s.drop(i)
	return true
}

func (s *Space) collider(id uuid.UUID) (int32, bool) {
	i, ok := s.byID[id]
	return i, ok && !s.items[i].character && s.items[i].body == 0
}

// Collider returns a collider as it is now.
func (s *Space) Collider(id uuid.UUID) (Collider, bool) {
	i, ok := s.collider(id)
	if !ok {
		return Collider{}, false
	}
	return s.items[i].Collider, true
}

// Move puts a collider at a new position and rotation. Queries see it
// there at once. A kinematic collider gets there during the next step, in
// a straight line from where the last one left it and turning the short
// way; characters ride on it and are pushed by it. A straight move pushes
// exactly at any speed. One that also turns pushes in up to 4096 parts: it
// may pass a character if its far end goes more than about a thousand
// times the character's half width in one step. To make a collider jump,
// remove it and add it again. A body is put somewhere else by SetBody.
func (s *Space) Move(id uuid.UUID, position mgl32.Vec2, rotation float32) error {
	i, ok := s.collider(id)
	if !ok {
		return fmt.Errorf("flat: move: no collider %s", id)
	}
	if err := checkPose(position, rotation); err != nil {
		return fmt.Errorf("flat: move collider %s: %w", id, err)
	}
	it := &s.items[i]
	if it.Position == position && it.Rotation == rotation {
		return nil
	}
	// A trigger on its way finds what sleeps without waking it.
	wakes := !it.Trigger || it.Motion != Kinematic
	if wakes {
		s.disturb(i)
	}
	turned := it.Rotation != rotation
	it.Position, it.Rotation = position, rotation
	if turned {
		it.pose()
	} else {
		it.pos = wide(position)
	}
	s.reinsert(i)
	if it.Motion == Kinematic && !it.moved {
		it.moved = true
		s.moved = append(s.moved, i)
	}
	if wakes {
		s.disturb(i)
		s.tug(i)
	}
	return nil
}

// reinsert tells the tree that item i moved. A moving item's leaf is
// larger than it, so that most moves leave the tree alone.
func (s *Space) reinsert(i int32) {
	it := &s.items[i]
	lo, hi := add(it.pos, it.hull.lo), add(it.pos, it.hull.hi)
	if n := s.tree.at(it.leaf); n.lo[0] <= lo[0] && n.lo[1] <= lo[1] && n.hi[0] >= hi[0] && n.hi[1] >= hi[1] {
		if perimeter(n.lo, n.hi) <= perimeter(lo, hi)+1 {
			return
		}
	}
	s.tree.remove(it.leaf)
	const slack = 0.2
	it.leaf = s.tree.insert(i, sub(lo, vec{slack, slack}), add(hi, vec{slack, slack}))
}

// Clone returns an independent copy, for a snapshot to come back to. Copy
// the characters with it.
func (s *Space) Clone() *Space {
	c := &Space{
		items: slices.Clone(s.items), free: slices.Clone(s.free),
		byID:  make(map[uuid.UUID]int32, len(s.byID)),
		tree:  tree{nodes: slices.Clone(s.tree.nodes), root: s.tree.root, free: s.tree.free},
		moved: slices.Clone(s.moved), solid: slices.Clone(s.solid), chars: slices.Clone(s.chars),
		steps: s.steps, pairs: slices.Clone(s.pairs),
		events: slices.Clone(s.events), crushed: slices.Clone(s.crushed),
		sensors: s.sensors, dyn: s.dyn.clone(),
	}
	for i := range c.items {
		if c.items[i].used {
			c.byID[c.items[i].ID] = int32(i)
		}
	}
	return c
}
