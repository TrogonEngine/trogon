//god3:sim

package physics

import (
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// What the collider pass made of each collider in the last step, so that
// a step in a world that mostly stands still does not build every shape
// again. Storage order rarely changes, so a collider is looked for at its
// place in that order, and its shape is reused while the entity and its
// components are the same bit for bit: the result is what building it
// again would give. All of it is scratch, which a checkpoint discards.

// seenCollider is one collider at its place in storage order.
type seenCollider struct {
	e    world.Entity
	id   uuid.UUID
	c    physics.Collider
	g    world.GlobalTransform
	sh   shape // fromCollider's, with id; a hull or compound built
	base shape // a hull or compound of a mesh before it is built
	turn quat  // a kinematic collider's rotation
	pass uint64

	// A rigid body's mass and massOf's answer for it.
	mass, invMass float32
	inertia       vec3
	axes          quat
	locked        bool
	massOK        bool

	// The mesh revision sh was built at.
	solidRev uint32
	solidOK  bool

	// A mesh trigger's or a kinematic mesh's triangles, for mesh revision
	// trisRev.
	tris    []shape
	trisRev uint32
	trisOK  bool

	scanAt  int32  // where the shape went in space.scan, or -1
	scanRev uint32 // and its mesh revision there
}

// seen returns the collider of entity e, with ID id, collider c and
// transform g, reusing what the last step made of it, and whether it is
// as the last step left it.
func (sp *space) seen(e world.Entity, id uuid.UUID, c *physics.Collider, g *world.GlobalTransform) (*seenCollider, bool) {
	i := sp.visited
	sp.visited++
	if i == len(sp.colliders) {
		sp.colliders = append(sp.colliders, seenCollider{})
	}
	m := &sp.colliders[i]
	last := m.pass+1 == sp.pass
	m.pass = sp.pass
	if m.e == e && m.id == id && sameCollider(&m.c, c) && sameGlobal(&m.g, g) {
		return m, last
	}
	*m = seenCollider{e: e, id: id, c: *c, g: *g, pass: sp.pass, tris: m.tris[:0], scanAt: -1}
	fromCollider(&m.sh, c, g.Position, g.Rotation, g.Scale)
	m.sh.id = id
	if m.sh.fromMesh != 0 {
		m.base = m.sh
	}
	if c.Motion == physics.MotionKinematic {
		m.turn = normQuat(g.Rotation)
	}
	return m, false
}

// massOf is massOf(&m.sh, mass, locked), kept for what it was asked.
func (m *seenCollider) massOf(mass float32, locked bool) (float32, vec3, quat) {
	if !m.massOK || !same(m.mass, mass) || m.locked != locked {
		m.invMass, m.inertia, m.axes = massOf(&m.sh, mass, locked)
		m.mass, m.locked, m.massOK = mass, locked, true
	}
	return m.invMass, m.inertia, m.axes
}

// triangles appends the triangles of mesh collider sh, which is m's with
// its mesh revision, to dst.
func (p *Plugin) seenTriangles(dst []shape, m *seenCollider, sh *shape) []shape {
	if m.trisOK && m.trisRev == sh.rev {
		return append(dst, m.tris...)
	}
	n := len(dst)
	dst = p.triangles(dst, sh)
	m.tris = append(m.tris[:0], dst[n:]...)
	m.trisRev, m.trisOK = sh.rev, true
	return dst
}

func same(a, b float32) bool { return math.Float32bits(a) == math.Float32bits(b) }

func same3(a, b vec3) bool { return same(a[0], b[0]) && same(a[1], b[1]) && same(a[2], b[2]) }

func sameCollider(a, b *physics.Collider) bool {
	return a.Shape == b.Shape && a.Motion == b.Motion && a.Trigger == b.Trigger &&
		a.Layer == b.Layer && a.Mask == b.Mask && a.Mesh == b.Mesh &&
		same3(a.Center, b.Center) && same3(a.HalfExtents, b.HalfExtents) &&
		same(a.Radius, b.Radius) && same(a.Height, b.Height)
}

func sameGlobal(a, b *world.GlobalTransform) bool {
	return same3(a.Position, b.Position) && same3(a.Scale, b.Scale) &&
		same(a.Rotation.W, b.Rotation.W) && same3(a.Rotation.V, b.Rotation.V)
}

// refOrder sorts a step's list of entities by stable ID. Storage order
// rarely changes, so it first tries the permutation that sorted the last
// step's list. IDs are unique, so the result is the one a sort gives.
type refOrder struct {
	perm []int32
	tmp  []charRef
}

func (o *refOrder) sort(refs []charRef) {
	n := len(refs)
	o.tmp = slices.Grow(o.tmp[:0], n)[:n]
	if len(o.perm) == n {
		sorted := true
		for k, i := range o.perm {
			o.tmp[k] = refs[i]
			if k > 0 && compareUUID(o.tmp[k-1].id, o.tmp[k].id) >= 0 {
				sorted = false
				break
			}
		}
		if sorted {
			copy(refs, o.tmp)
			return
		}
	}
	o.perm = slices.Grow(o.perm[:0], n)[:n]
	for i := range o.perm {
		o.perm[i] = int32(i)
	}
	slices.SortFunc(o.perm, func(a, b int32) int { return compareUUID(refs[a].id, refs[b].id) })
	for k, i := range o.perm {
		o.tmp[k] = refs[i]
	}
	copy(refs, o.tmp)
}

// jointOther is the entity at the other end of a joint, as the last step
// found it.
type jointOther struct {
	joint, other uuid.UUID
	e            world.Entity
}
