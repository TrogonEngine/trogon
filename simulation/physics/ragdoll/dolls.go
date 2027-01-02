//god3:sim

package ragdoll

import (
	"fmt"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Why a character does not get up. It stays down.
const (
	// ErrNoRoom is that its capsule fits nowhere near where it lies.
	ErrNoRoom core.Error = "ragdoll: no room to stand"
	// ErrNoGround is that there is nothing to stand on under it, or only
	// what is steeper than it climbs.
	ErrNoGround core.Error = "ragdoll: no ground to stand on"
	// ErrNotDown is that it has no bodies, or not yet.
	ErrNotDown core.Error = "ragdoll: it is not down"
)

// Lie is how a character lies, by its first bone.
type Lie uint8

// The ways to lie. A character gets up from its back towards its feet, and
// from its face towards its head: where it looks once it stands.
const (
	OnBack Lie = iota
	OnFace
)

func (l Lie) String() string {
	if l == OnBack {
		return "back"
	}
	return "face"
}

// Blow is an impulse in N·s at a point in the world. It goes to the bone
// that is nearest to it. The zero Blow is none.
type Blow struct {
	Impulse, Point mgl32.Vec3
}

// Dolls lets the characters of one world fall and get up: the resource [Of]
// returns. Use it on the goroutine that drives the App, between ticks or in
// a system.
//
//god3:world
type Dolls struct {
	p *Plugin
	w *core.World

	// Handles of what the components say, found again when they change.
	list   []live // by ID
	found  []live // scratch
	epoch  uint64
	sweep  bool // there may be parts without a fall
	logged map[refusal]bool

	hits    []physics.Hit // scratch
	touched []uuid.UUID
}

// live is a root that is there.
type live struct {
	id     uuid.UUID
	e      world.Entity
	doll   core.Text
	spec   *spec          // nil without a doll
	joints []world.Entity // none until all are there
	bodies []world.Entity // none unless looked up
}

// refusal is something wrong that was logged.
type refusal struct {
	root uuid.UUID
	why  string
}

// Of returns the Dolls of a world, which every world has once the plugin
// runs.
func Of(w *core.World) (*Dolls, bool) { return w.Resource[*Dolls]() }

// find returns a root and its state.
func (c *Dolls) find(root uuid.UUID) (world.Store, *live, *Ragdoll, error) {
	s, _ := world.StoreOf(c.w)
	e, ok := s.Lookup(root)
	if !ok {
		return nil, nil, nil, c.wrap(root, core.Codef(core.CodeNotFound, "it does not exist"))
	}
	rd := world.Read[Ragdoll](nil, s).Get(e)
	if rd == nil {
		return nil, nil, nil, c.wrap(root, core.Codef(core.CodeNotFound, "it has no physics.ragdoll"))
	}
	c.p.run.gather(nil, c, s)
	i, ok := slices.BinarySearchFunc(c.list, root, func(l live, id uuid.UUID) int { return l.id.Compare(id) })
	if !ok {
		return nil, nil, nil, c.wrap(root, core.Codef(core.CodeInvalid, "it has no world.transform"))
	}
	l := &c.list[i]
	if err := c.resolve(nil, s, l); err != nil {
		return nil, nil, nil, c.wrap(root, err)
	}
	return s, l, rd, nil
}

func (c *Dolls) wrap(root uuid.UUID, err error) error {
	return fmt.Errorf("%s: entity %s of world %q: %w", ID, root, c.w.Name(), err)
}

// Err returns why a character cannot fall, or nil when it can: a doll that
// is unknown, a joint that is not there or has another parent, or a scale
// that bodies cannot have.
func (c *Dolls) Err(root uuid.UUID) error {
	s, l, _, err := c.find(root)
	if err != nil {
		return err
	}
	return c.check(s, l)
}

func (c *Dolls) check(s world.Store, l *live) error {
	if _, err := sizeOf(s, l.e); err != nil {
		return c.wrap(l.id, err)
	}
	for i, e := range l.joints {
		g, _ := world.WorldTransform(s, e)
		if !finite3(g.Position) || !finite3(g.Scale) || g.Scale[0] == 0 || g.Scale[1] == 0 || g.Scale[2] == 0 {
			return c.wrap(l.id, core.Codef(core.CodeInvalid, "joint %q has a place that is not finite, or a scale of 0", l.spec.names[i]))
		}
	}
	return nil
}

// sizeOf returns the scale of a root in the world.
func sizeOf(s world.Store, e world.Entity) (float32, error) {
	g, _ := world.WorldTransform(s, e)
	size := g.Scale[0]
	switch {
	case !finite3(g.Position) || !finite(g.Rotation.W) || !finite3(g.Rotation.V):
		return 0, core.Codef(core.CodeInvalid, "its place in the world is not finite")
	case !(abs(g.Scale[1]-size) <= abs(size)*1e-3 && abs(g.Scale[2]-size) <= abs(size)*1e-3):
		return 0, core.Codef(core.CodeInvalid, "its scale in the world is %v; bodies need the same on every axis", g.Scale)
	case !(size >= 0.01 && size <= 100):
		return 0, core.Codef(core.CodeInvalid, "its scale in the world is %v; bodies need one from 0.01 to 100", size)
	}
	return size, nil
}

// Fall lets a character go. At the end of the tick, or of the next one
// between ticks, it has bodies where its bones are, with the speeds that the
// animation gave them, and its physics.character stops colliding. One that is
// down takes the blow only, and one that gets up falls again.
func (c *Dolls) Fall(root uuid.UUID, blow Blow) error {
	s, l, rd, err := c.find(root)
	if err != nil {
		return err
	}
	if !finite3(blow.Impulse) || !finite3(blow.Point) {
		return c.wrap(root, core.Codef(core.CodeInvalid, "the blow %v at %v is not finite", blow.Impulse, blow.Point))
	}
	switch rd.State {
	case Up:
		// The end of a fall that lost a joint could not reach the links.
		links := world.Write[Link](nil, s)
		for _, e := range l.joints {
			links.Get(e).forget()
		}
	case Down, Called:
		if c.lies(s, l) {
			rd.State, rd.Length = Down, 0
			s.Touch()
			return c.hit(s, l, blow)
		}
	case Falling:
		// Two blows in a tick add up where the harder one is.
		if length(rd.Impulse) > length(blow.Impulse) {
			blow.Point = rd.Point
		}
		blow.Impulse = add(rd.Impulse, blow.Impulse)
	}
	if err := c.check(s, l); err != nil {
		return err
	}
	rd.State, rd.Impulse, rd.Point = Falling, blow.Impulse, blow.Point
	s.Touch()
	return nil
}

// hit gives a blow to the nearest body.
func (c *Dolls) hit(s world.Store, l *live, blow Blow) error {
	if blow.Impulse == (vec3{}) {
		return nil
	}
	sp, _ := physics.SpaceOf(c.w)
	size, err := sizeOf(s, l.e)
	if err != nil {
		return c.wrap(l.id, err)
	}
	locals := world.Read[world.Transform](nil, s)
	best, least := 0, float32(math.MaxFloat32)
	for i := range l.bodies {
		if d := l.spec.bones[i].distance(poseOf(locals.Get(l.bodies[i])), size, blow.Point); d < least {
			best, least = i, d
		}
	}
	return sp.ApplyImpulse(s.ID(l.bodies[best]), blow.Impulse, blow.Point)
}

// distance is how far a point is from a body, below 0 inside it.
func (b *bone) distance(p pose, size float32, point vec3) float32 {
	from, to, r := b.core(p, size)
	return segments(from, to, point, point) - r
}

// lies finds the bodies and reports whether all are there.
func (c *Dolls) lies(s world.Store, l *live) bool {
	parts := world.Read[Part](nil, s)
	if len(l.bodies) == len(l.spec.bones) {
		there := true
		for _, e := range l.bodies {
			there = there && parts.Get(e) != nil
		}
		if there {
			return true
		}
	}
	l.bodies = l.bodies[:0]
	for i := range l.spec.bones {
		e, ok := s.Lookup(bodyID(l.id, l.spec.bones[i].seed))
		if !ok || parts.Get(e) == nil || !s.Has(e, world.TransformComponentID) {
			l.bodies = l.bodies[:0]
			return false
		}
		l.bodies = append(l.bodies, e)
	}
	return true
}

// Asleep reports whether a character is down and all its bodies are at rest:
// the time to get up.
func (c *Dolls) Asleep(root uuid.UUID) bool {
	s, l, rd, err := c.find(root)
	if err != nil || rd.State != Down || !c.lies(s, l) {
		return false
	}
	for _, e := range l.bodies {
		b, _ := s.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody)
		if b == nil || !b.Sleeping {
			return false
		}
	}
	return true
}

// Rise tells a character that is down to get up, and returns how it lies. At
// the end of the tick, or of the next one between ticks, the bodies go, the
// root stands on the ground under the first bone, or at most a step aside
// where there is room, and its physics.character collides again. From there
// the joints go from the pose it lay in to what the animation writes, in the
// given time.
//
// In no more than a tick, 0 say, it hands the pose over instead: nothing
// blends, and the joints stay as they lay until the animation moves them. In
// the next tick, before [SystemPose], the state is Rising with Ticks 0 and
// Length 1, and the [Link] of each joint holds in FromAt and FromTurn the
// local pose that it lay in: for an animation that blends from there by
// itself. After SystemPose it is Up.
//
// It fails with [ErrNoRoom] or [ErrNoGround] when it cannot stand there, and
// then nothing changes.
func (c *Dolls) Rise(root uuid.UUID, over time.Duration) (Lie, error) {
	s, l, rd, err := c.find(root)
	if err != nil {
		return 0, err
	}
	if rd.State != Down && rd.State != Called || !c.lies(s, l) {
		return 0, c.wrap(root, ErrNotDown)
	}
	if over < 0 || over > time.Hour {
		return 0, c.wrap(root, core.Codef(core.CodeInvalid, "%v is no time to get up in", over))
	}
	size, err := sizeOf(s, l.e)
	if err != nil {
		return 0, c.wrap(root, err)
	}
	body := poseOf(world.Read[world.Transform](nil, s).Get(l.bodies[0]))
	lie, heading := l.spec.lies(body)
	spot, err := c.stand(s, l, rd, body.at, size)
	if err != nil {
		return lie, c.wrap(root, err)
	}
	rate := uint64(c.w.App().Clock().TickRate())
	second := uint64(time.Second)
	// A tick at least: the pose of the bodies is the first.
	ticks := max(1, (uint64(over)/second)*rate+(uint64(over)%second*rate+second-1)/second)
	rd.State, rd.Lie, rd.Spot, rd.Heading, rd.Length, rd.Ticks = Called, lie, spot, heading, uint32(ticks), 0
	s.Touch()
	return lie, nil
}

// Put stands a character somewhere in the world at the end of the tick,
// whatever it is doing, without a blend and without looking for room: to
// start again elsewhere.
func (c *Dolls) Put(root uuid.UUID, at mgl32.Vec3, turn mgl32.Quat) error {
	s, l, rd, err := c.find(root)
	if err != nil {
		return err
	}
	if !finite3(at) || !finite(turn.W) || !finite3(turn.V) || !isUnit(turn) {
		return c.wrap(root, core.Codef(core.CodeInvalid, "%v turned by %v is no place", at, turn))
	}
	if rd.State == Rising || rd.State == Falling && rd.Length > 0 { // leave the blend
		for _, e := range l.joints {
			tr, link := world.Read[world.Transform](nil, s).Get(e), world.Read[Link](nil, s).Get(e)
			tr.Position, tr.Rotation = link.ToAt, link.ToTurn
			link.forget()
		}
	}
	rd.State, rd.Spot, rd.Heading, rd.Length, rd.Ticks = Called, at, unit(turn), 0, 0
	s.Touch()
	return nil
}

// lies returns how the first body lies, and which way the root turns to
// stand up from there.
func (s *spec) lies(body pose) (Lie, quat) {
	up, front := rotate(body.rot, s.bones[0].up), rotate(body.rot, s.bones[0].front)
	lie := OnBack
	if front[1] < 0 {
		lie = OnFace
	}
	to := flat(front)
	if along := flat(up); dot(along, along) > dot(to, to) {
		if to = along; lie == OnBack {
			to = neg(along)
		}
	}
	from, _ := normalize(flat(s.Front))
	to, _ = normalize(to)
	if to == (vec3{}) {
		return lie, identity()
	}
	return lie, between(from, to)
}

const (
	reach   = 2     // m down to the ground, at scale 1
	gap     = 0.006 // m between the capsule and what it stands on: a little over the skin of package physics
	aside   = 0.25  // m, how far apart the places to stand are
	asideAt = 2     // and how many of them in a direction
)

// stand finds where the root can stand, next to a place above the ground.
func (c *Dolls) stand(s world.Store, l *live, rd *Ragdoll, from vec3, size float32) (vec3, error) {
	sp, _ := physics.SpaceOf(c.w)
	body := world.Read[physics.CharacterBody](nil, s).Get(l.e)
	mask := rd.Mask
	if body == nil {
		mask = l.spec.Mask
	}
	ground := false
	for ring := range asideAt + 1 {
		for k := range max(1, 8*min(ring, 1)) {
			sin, cos := exact.Sincos(float64(k) * (math.Pi / 4))
			step := float32(aside * float32(ring))
			at := add(from, vec3{float32(float32(sin) * step), 0, float32(float32(cos) * step)})
			if ring > 0 {
				if body == nil {
					break // it needs no room, and there is no ground here
				}
				if _, hit := c.ray(s, sp, l.id, from, sub(at, from), step, mask); hit {
					continue // behind a wall
				}
			}
			floor, ok := c.ray(s, sp, l.id, at, vec3{0, -1, 0}, float32(reach*size), mask)
			if !ok {
				continue
			}
			if body == nil {
				return floor.Point, nil
			}
			up := floor.Normal[1]
			if !(up > 0.01) || up < float32(exact.Cos(float64(clamp(body.MaxSlope, 0, math.Pi/2)))) {
				continue
			}
			ground = true
			if spot, ok := c.fit(s, sp, l.id, body, floor.Point, up, mask); ok {
				return spot, nil
			}
		}
	}
	if !ground {
		return vec3{}, ErrNoGround
	}
	return vec3{}, ErrNoRoom
}

// fit finds the lowest place for the capsule over a point of the floor, up
// to a step above it: on stairs it stands on the edges.
func (c *Dolls) fit(s world.Store, sp physics.Space, root uuid.UUID, body *physics.CharacterBody, floor vec3, up float32, mask uint32) (vec3, bool) {
	free := func(high float32) bool {
		a := add(floor, vec3{0, body.Radius + high, 0})
		c.touched = sp.OverlapCapsule(a, add(a, vec3{0, body.Height, 0}), body.Radius, physics.Filter{Mask: mask}, c.touched[:0])
		return !slices.ContainsFunc(c.touched, func(id uuid.UUID) bool { return !own(s, root, id) })
	}
	low := float32(body.Radius*(1/up-1)) + gap // on a slope its round end is above the point
	if free(low) {
		return add(floor, vec3{0, low, 0}), true
	}
	high := low + max(body.StepHeight, 0)
	if !free(high) {
		return vec3{}, false
	}
	for range 7 {
		if mid := float32((low + high) * 0.5); free(mid) {
			high = mid
		} else {
			low = mid
		}
	}
	return add(floor, vec3{0, high, 0}), true
}

// own reports whether an entity is a character's own body, or itself.
func own(s world.Store, root, id uuid.UUID) bool {
	if id == root {
		return true
	}
	e, ok := s.Lookup(id)
	if !ok {
		return false
	}
	p, _ := s.Get(e, PartComponentID).(*Part)
	return p != nil && p.Root == root
}

// ray is the nearest hit that is not on the character itself.
func (c *Dolls) ray(s world.Store, sp physics.Space, root uuid.UUID, from, dir vec3, far float32, mask uint32) (physics.Hit, bool) {
	c.hits = sp.RayCastAll(from, dir, far, physics.Filter{Mask: mask}, c.hits[:0])
	for _, h := range c.hits {
		if !own(s, root, h.Entity) {
			return h, true
		}
	}
	return physics.Hit{}, false
}
