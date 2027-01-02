//god3:sim

package flat

import (
	"cmp"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

const (
	maxSpeed   = 1e4  // m/s
	maxTurn    = 3    // radians a step, under the half turn that looks like none
	sleepSpeed = 0.05 // m/s, of the fastest point
	sleepAfter = 0.5  // seconds
)

// dynamics is what a Space has for its bodies. A space that never had any
// has none, and steps without it.
type dynamics struct {
	gravity  vec
	bodies   []body // by ID, unless unsorted
	unsorted bool
	asleep   int     // how many bodies sleep
	joints   []joint // by ID
	people   []person
	h        float64 // the substep of the last step

	// cache holds the contacts of the last step, and those of the bodies
	// woken since; dormant those of the sleeping bodies. A body's own are
	// one run, by the other's ID.
	cache, dormant []manifold
	stale          bool // dormant holds runs of bodies that woke
	contacts       []ContactEvent

	// The rest is scratch.

	was      []manifold
	tidied   []manifold
	awake    []int32 // bodies, by ID
	slots    []slot  // of the awake bodies, then one for all that rests, then the movers
	movers   []obstacle
	near     []candidate // what may touch a mover
	found    []candidate // of one body
	parent   []int32     // per awake body: union-find
	calm     []float64   // per awake body, for its root: the least time still
	joined   []uint64    // pairs of items that a joint keeps from colliding
	checked  bool        // joined is up to date
	sweeps   []int32     // bodies that went far
	ring     []int32     // bodies that sleep together
	crowd    []person
	stiff    soft // of the joints
	inverseH float64
}

// person is a character as the last step began with it, to tell whether
// it changed.
type person struct {
	id          uuid.UUID
	lo, hi      vec
	velocity    mgl32.Vec2
	push        float32
	layer, mask uint32
}

// obstacle is something that moves as it wants: a kinematic collider on
// its way, or a character.
type obstacle struct {
	item      int32
	character bool
	hull      hull
	pos, move vec // at the start of the step, and during it
	pad       float64
	drive     vec     // a character: the velocity it adds to that by walking
	push      float64 // and the force it has for it
	floor     uuid.UUID
}

// candidate is something that the body may touch.
type candidate struct{ body, item, slot int32 }

// ContactEvent is one step's state of the contact between a body and
// something solid. A sleeping body keeps its contacts but reports none
// until it wakes.
type ContactEvent struct {
	// Body is the body. Other is what it touches: a collider, a character
	// or a body; between two bodies, Body is the one with the lower ID.
	Body, Other uuid.UUID
	Phase       physics.TriggerPhase
	// Point is where the pair presses hardest, Normal the surface normal
	// there, facing Body. Both are zero in a TriggerExit.
	Point, Normal mgl32.Vec2
	// Impulse is the normal impulse of the step over the whole contact, in
	// N·s: the weight times the step's duration for a body at rest, more
	// for an impact. It is 0 in a TriggerExit.
	Impulse float32
}

// Contacts returns the bodies' contact events of the last step, sorted by
// Body then Other. What was removed reports its exits at the next step.
// The next step reuses the slice.
func (s *Space) Contacts() []ContactEvent {
	if s.dyn == nil {
		return nil
	}
	return s.dyn.contacts
}

func (s *Space) dynamic() *dynamics {
	if s.dyn == nil {
		s.dyn = &dynamics{}
	}
	return s.dyn
}

// clone copies what lasts from step to step.
func (d *dynamics) clone() *dynamics {
	if d == nil {
		return nil
	}
	return &dynamics{
		gravity: d.gravity, bodies: slices.Clone(d.bodies), unsorted: d.unsorted, asleep: d.asleep,
		joints: slices.Clone(d.joints), people: slices.Clone(d.people), h: d.h,
		cache: slices.Clone(d.cache), dormant: slices.Clone(d.dormant), stale: d.stale, contacts: slices.Clone(d.contacts),
	}
}

// wake wakes a body and its island.
func (s *Space) wake(b *body) {
	d := s.dyn
	b.still = 0
	if !b.Sleeping {
		return
	}
	for _, i := range s.others(b) {
		d.rise(i)
	}
	d.rise(s.items[b.item].body - 1)
}

// others returns the bodies that sleep with b, in their order. The next call
// reuses the slice.
func (s *Space) others(b *body) []int32 {
	d := s.dyn
	d.ring = d.ring[:0]
	for i := b.next; i != b.item; {
		k := s.items[i].body - 1
		d.ring = append(d.ring, k)
		i = d.bodies[k].next
	}
	slices.Sort(d.ring)
	return d.ring
}

// rise wakes one body, with the contacts it fell asleep with.
func (d *dynamics) rise(i int32) {
	b := &d.bodies[i]
	b.Sleeping, b.still = false, 0
	d.asleep--
	first := int32(len(d.cache))
	d.cache = append(d.cache, d.dormant[b.first:b.first+b.count]...)
	b.first = first
	d.stale = true
	d.awake = append(d.awake, i) // for rouse
}

// disturb wakes the bodies near item i, where it is and where it was.
func (s *Space) disturb(i int32) {
	if s.dyn == nil || s.dyn.asleep == 0 {
		return
	}
	it := &s.items[i]
	lo, hi := add(it.pos, it.hull.lo), add(it.pos, it.hull.hi)
	if it.moved && it.body == 0 {
		r := it.hull.reach()
		lo, hi = vmin(lo, sub(it.prior, vec{r, r})), vmax(hi, add(it.prior, vec{r, r}))
	}
	s.stir(lo, hi)
}

// stir wakes the bodies near the box lo-hi.
func (s *Space) stir(lo, hi vec) {
	if s.dyn.asleep == 0 {
		return
	}
	var w walk
	w.over(&s.tree, sub(lo, vec{ahead, ahead}), add(hi, vec{ahead, ahead}))
	for i, ok := w.next(); ok; i, ok = w.next() {
		if k := s.items[i].body; k > 0 {
			if b := &s.dyn.bodies[k-1]; b.Sleeping {
				s.wake(b)
			}
		}
	}
}

// tidy drops the runs of the bodies that woke from dormant.
func (d *dynamics) tidy() {
	if !d.stale {
		return
	}
	d.stale = false
	d.tidied = d.tidied[:0]
	for i := range d.bodies {
		if b := &d.bodies[i]; b.Sleeping {
			first := int32(len(d.tidied))
			d.tidied = append(d.tidied, d.dormant[b.first:b.first+b.count]...)
			b.first = first
		}
	}
	d.dormant, d.tidied = d.tidied, d.dormant
}

// simulate moves the bodies. The characters have not moved yet: they are
// obstacles where they stand, that push by how they are about to walk.
func (s *Space) simulate(dt float64, characters []Character) {
	d := s.dyn
	s.sortBodies()
	s.obstacles(dt, characters)
	d.awake = d.awake[:0]
	for i := range d.bodies {
		if !d.bodies[i].Sleeping {
			d.awake = append(d.awake, int32(i))
		}
	}
	s.rouse(dt)
	d.tidy()
	s.prepare(dt)
	s.meetAll(dt)
	s.solve(dt)
	s.settleJoints(dt)
	s.arrive(dt)
	s.rest(dt)
	s.report()
}

// prepare fills in the slots of the awake bodies and of what they may
// touch, and widens their bounds in the tree by how far they may go.
func (s *Space) prepare(dt float64) {
	d := s.dyn
	d.slots = d.slots[:0]
	for k, i := range d.awake {
		b := &d.bodies[i]
		b.slot = int32(k)
		b.speed = b.pace(d.gravity, dt)
		b.margin = clamp(b.speed, ahead, max(ahead, b.small/2))
		d.slots = append(d.slots, slot{v: b.v, w: b.w, im: b.im, ii: b.ii, dq: rotation{1, 0}, at: b.com})
		s.fit(b.item, b.margin)
	}
	d.slots = append(d.slots, slot{dq: rotation{1, 0}})
	for k := range d.movers {
		o := &d.movers[k]
		it := &s.items[o.item]
		sl := slot{v: scale(o.move, 1/dt), dq: rotation{1, 0}, at: o.pos}
		if !o.character {
			sl.w = turn(it.was, it.angle) / dt
		}
		d.slots = append(d.slots, sl)
	}

	// Which bodies may touch a mover is asked from its side: the tree
	// knows where it ends, not its way there.
	d.near = d.near[:0]
	for k := range d.movers {
		o := &d.movers[k]
		lo, hi := add(o.pos, o.hull.lo), add(o.pos, o.hull.hi)
		if !o.character {
			r := o.hull.reach()
			lo, hi = vmin(lo, sub(o.pos, vec{r, r})), vmax(hi, add(o.pos, vec{r, r}))
		}
		lo, hi = add(lo, vmin(o.move, vec{})), add(hi, vmax(o.move, vec{}))
		pad := vec{o.pad, o.pad}
		var w walk
		w.over(&s.tree, sub(lo, pad), add(hi, pad))
		for i, ok := w.next(); ok; i, ok = w.next() {
			if n := s.items[i].body; n > 0 && !d.bodies[n-1].Sleeping {
				d.near = append(d.near, candidate{n - 1, o.item, int32(len(d.awake) + 1 + k)})
			}
		}
	}
	slices.SortFunc(d.near, func(a, b candidate) int {
		if c := cmp.Compare(a.body, b.body); c != 0 {
			return c
		}
		return cmp.Compare(a.slot, b.slot)
	})
	if !d.checked {
		d.checked = true
		d.joined = d.joined[:0]
		for i := range d.joints {
			if j := &d.joints[i]; j.b >= 0 && !j.Collide {
				d.joined = append(d.joined, couple(j.a, j.b))
			}
		}
		slices.Sort(d.joined)
	}
}

// pace returns the farthest that any point of the body may go in a step.
func (b *body) pace(gravity vec, dt float64) float64 {
	pull := float64(length(gravity)*math.Abs(float64(b.GravityScale))) + float64(length(b.force)*b.im)
	turn := float64((math.Abs(b.w) + float64(math.Abs(b.torque)*b.ii*dt)) * b.reach)
	return float64((length(b.v) + float64(pull*dt) + turn) * dt)
}

func couple(a, b int32) uint64 { return uint64(min(a, b))<<32 | uint64(max(a, b)) }

// apart reports whether a joint keeps two items from colliding.
func (d *dynamics) apart(a, b int32) bool {
	if len(d.joined) == 0 {
		return false
	}
	_, ok := slices.BinarySearch(d.joined, couple(a, b))
	return ok
}

// fit makes the leaf of body item i hold its bounds and pad around them.
func (s *Space) fit(i int32, pad float64) {
	it := &s.items[i]
	lo, hi := add(it.pos, sub(it.hull.lo, vec{pad, pad})), add(it.pos, add(it.hull.hi, vec{pad, pad}))
	if n := s.tree.at(it.leaf); n.lo[0] <= lo[0] && n.lo[1] <= lo[1] && n.hi[0] >= hi[0] && n.hi[1] >= hi[1] &&
		perimeter(n.lo, n.hi) <= perimeter(lo, hi)+1 {
		return
	}
	s.tree.remove(it.leaf)
	const slack = 0.1
	it.leaf = s.tree.insert(i, sub(lo, vec{slack, slack}), add(hi, vec{slack, slack}))
}

// rouse wakes the sleeping bodies that an awake one touches or is about to.
func (s *Space) rouse(dt float64) {
	d := s.dyn
	if d.asleep == 0 {
		return
	}
	n := len(d.awake)
	var p poly
	for k := 0; k < len(d.awake) && d.asleep > 0; k++ {
		i := d.awake[k]
		b := &d.bodies[i]
		it := &s.items[b.item]
		pad := b.pace(d.gravity, dt) + slop
		box := vec{pad, pad}
		var w walk
		w.over(&s.tree, add(it.pos, sub(it.hull.lo, box)), add(it.pos, add(it.hull.hi, box)))
		for j, ok := w.next(); ok; j, ok = w.next() {
			if s.items[j].body == 0 {
				continue
			}
			o := &d.bodies[s.items[j].body-1]
			if !o.Sleeping || !b.collides(o) || d.apart(b.item, j) {
				continue
			}
			p.between(&s.items[j].hull, s.items[j].pos, &it.hull, it.pos)
			if sep, _ := p.separation(); sep >= pad {
				continue
			}
			s.wake(o) // which lists them
		}
	}
	if len(d.awake) > n {
		slices.Sort(d.awake)
	}
}

func (b *body) collides(o *body) bool { return b.Layer&o.Mask != 0 && o.Layer&b.Mask != 0 }

// rest puts to sleep the islands that have been still for long enough.
func (s *Space) rest(dt float64) {
	d := s.dyn
	d.parent, d.calm = d.parent[:0], d.calm[:0]
	for k, i := range d.awake {
		b := &d.bodies[i]
		// What pushes a body out of something, or hauls it in, moves it and
		// leaves it no speed.
		sl := &d.slots[k]
		if b.CanSleep && length(b.v)+float64(math.Abs(b.w)*b.reach) < sleepSpeed &&
			length(sl.dp)+float64(math.Abs(sl.da)*b.reach) < float64(sleepSpeed*dt) {
			b.still += dt
		} else {
			b.still = 0
		}
		d.parent = append(d.parent, int32(k))
	}
	rests := int32(len(d.awake))
	for i := range d.cache {
		m := &d.cache[i]
		if !m.touching {
			continue
		}
		if m.b < rests {
			d.unite(m.a, m.b)
		} else if o := &d.slots[m.b]; m.b > rests && (o.v != (vec{}) || o.w != 0) &&
			// What carries a character moves with what it carries.
			(!d.movers[m.b-rests-1].character || length(o.v) >= sleepSpeed) {
			d.bodies[d.awake[m.a]].still = 0
		}
	}
	for i := range d.joints {
		j := &d.joints[i]
		a := &d.bodies[s.items[j.a].body-1]
		if a.Sleeping {
			continue
		}
		if j.runs() {
			a.still = 0
		}
		if j.b < 0 {
			continue
		}
		if n := s.items[j.b].body; n > 0 {
			d.unite(a.slot, d.bodies[n-1].slot)
		} else if s.items[j.b].moved {
			a.still = 0
		}
	}
	for k, i := range d.awake {
		d.calm = append(d.calm, d.bodies[i].still)
		if r := d.root(int32(k)); r < int32(k) {
			d.calm[r] = min(d.calm[r], d.bodies[i].still)
		}
	}
	for k, i := range d.awake {
		r := d.root(int32(k))
		if d.calm[r] < sleepAfter {
			continue
		}
		b := &d.bodies[i]
		// The root comes first, and those that follow go in after it.
		b.next = b.item
		if first := &d.bodies[d.awake[r]]; first != b {
			b.next, first.next = first.next, b.item
		}
		b.Sleeping = true
		d.asleep++
		b.v, b.w = vec{}, 0
		b.publish()
		first := int32(len(d.dormant))
		d.dormant = append(d.dormant, d.cache[b.first:b.first+b.count]...)
		b.first = first
	}
}

func (d *dynamics) root(k int32) int32 {
	for d.parent[k] != k {
		d.parent[k] = d.parent[d.parent[k]]
		k = d.parent[k]
	}
	return k
}

// unite joins two islands under the body with the lower ID.
func (d *dynamics) unite(a, b int32) {
	if a, b = d.root(a), d.root(b); a < b {
		d.parent[b] = a
	} else {
		d.parent[a] = b
	}
}

// report turns the contacts of this step and the last into events.
func (s *Space) report() {
	d := s.dyn
	d.contacts = d.contacts[:0]
	ended := false
	exit := func(m *manifold) {
		d.contacts = append(d.contacts, ContactEvent{Body: m.idA, Other: m.idB, Phase: physics.TriggerExit})
		ended = true
	}
	for i := range d.cache {
		m := &d.cache[i]
		switch {
		case m.touching:
			e := ContactEvent{Body: m.idA, Other: m.idB, Phase: physics.TriggerStay, Normal: m.n.narrow()}
			if !m.touched {
				e.Phase = physics.TriggerEnter
			}
			at, hardest, sum := m.pts[0].p, 0.0, m.shoveSum
			for k := range m.count {
				if c := &m.pts[k]; c.sum > hardest {
					at, hardest = c.p, c.sum
				}
				sum += m.pts[k].sum
			}
			if m.shoveSum > hardest {
				at = m.shoveAt
			}
			e.Point, e.Impulse = at.narrow(), float32(sum)
			d.contacts = append(d.contacts, e)
		case m.touched:
			exit(m)
		}
	}
	for i := range d.was {
		if m := &d.was[i]; m.touching && !m.taken {
			exit(m)
		}
	}
	d.was = d.was[:0]
	// What fell asleep is kept in dormant: here it must not end.
	for i := range d.cache {
		if m := &d.cache[i]; d.bodies[d.awake[m.a]].Sleeping {
			m.touching = false
		}
	}
	if ended {
		slices.SortFunc(d.contacts, func(a, b ContactEvent) int {
			if c := a.Body.Compare(b.Body); c != 0 {
				return c
			}
			return a.Other.Compare(b.Other)
		})
	}
}

// settle ends the step for the bodies' items.
func (s *Space) settle() {
	for _, i := range s.dyn.awake {
		it := &s.items[s.dyn.bodies[i].item]
		it.prior, it.was, it.moved = it.pos, it.angle, false
	}
}

// sense records the bodies in triggers. Those asleep stay in what they
// were in: all that could change it wakes them, or is a trigger that
// moves, which swept deals with.
func (s *Space) sense() {
	d := s.dyn
	if s.sensors == 0 && len(s.prev) == 0 {
		return
	}
	for _, i := range d.awake {
		it := &s.items[d.bodies[i].item]
		path := [2]vec{it.prior, it.pos}
		s.entered(d.bodies[i].item, path[:])
	}
	if d.asleep == 0 {
		return
	}
	for _, p := range s.prev {
		t, ok := s.byID[p.trigger]
		b := s.find(p.other)
		if !ok || b == nil || !b.Sleeping {
			continue
		}
		it, tr := &s.items[b.item], &s.items[t]
		if tr.Trigger && tr.Mask&b.Layer != 0 && overlap(&tr.hull, tr.pos, &it.hull, it.pos) {
			s.pairs = append(s.pairs, p)
		}
	}
}
