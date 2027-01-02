package rigid

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Debris stores visible geometry and a smaller rigid-body proxy in a
// common local frame. No device handles or transient entity handles.
type Debris struct {
	Fragment
	Transform world.Transform
	Motion    physics.RigidBody
	Collider  physics.Collider
}

// Damage can be serialized alongside a save or streamed cell. Source
// remains destroyed even after the last piece has been cleaned up.
type Damage struct {
	Source uuid.UUID
	Pieces []Debris
	Impact vec
	Tick   uint64
}

// ShatterMesh cuts a closed, outward-wound convex triangle mesh on the
// first contact meeting threshold. Seeds and geometry are in entity-local
// metres. Static scenery gains a dynamic mass of staticMass kg. Dynamic
// roots retain their motion and mass. Call outside store iteration.
func ShatterMesh(store world.Store, e world.Entity, src *gfx.MeshData, impacts []physics.ContactEvent, threshold, staticMass float32, ids []uuid.UUID, seeds []vec, tick uint64) (*Damage, error) {
	id := store.ID(e)
	if id == (uuid.UUID{}) || !(threshold > 0 && threshold <= math.MaxFloat32) || len(ids) < 2 || len(ids) > 64 || len(seeds) != len(ids) {
		return nil, errors.New("rigid: invalid mesh fracture settings")
	}
	var event *physics.ContactEvent
	for i := range impacts {
		hit := &impacts[i]
		if hit.Phase == physics.TriggerEnter && hit.Impulse >= threshold && (hit.Body == id || hit.Other == id) {
			event = hit
			break
		}
	}
	if event == nil {
		return nil, nil
	}
	transform, _ := store.Get(e, world.TransformComponentID).(*world.Transform)
	source, _ := store.Get(e, physics.ColliderComponentID).(*physics.Collider)
	if transform == nil || transform.Scale != (vec{1, 1, 1}) || store.Get(e, world.ParentComponentID) != nil || source == nil || source.Trigger {
		return nil, errors.New("rigid: expected an unscaled solid root")
	}
	parent := Body{ID: id, Transform: *transform, Center: source.Center, Motion: physics.DefaultRigidBody()}
	parent.Motion.Mass = staticMass
	if body, ok := store.Get(e, physics.RigidBodyComponentID).(*physics.RigidBody); ok {
		parent.Motion = *body
	}
	if !(parent.Motion.Mass > 0 && parent.Motion.Mass <= math.MaxFloat32) {
		return nil, errors.New("rigid: invalid debris mass")
	}
	bounds, radius, err := meshPlanes(src)
	if err != nil {
		return nil, err
	}
	c := *source
	c.Mesh = uuid.UUID{}
	c.Center = vec{}
	c.Motion = physics.MotionStatic
	geometry, specs, err := fractureHull(parent, c, ids, seeds, bounds, radius)
	if err != nil {
		return nil, err
	}
	damage := &Damage{Source: id, Impact: event.Point, Tick: tick, Pieces: make([]Debris, len(specs))}
	for i, s := range specs {
		s.offset = sub(s.offset, parent.Center)
		damage.Pieces[i] = s.debris(parent)
		damage.Pieces[i].Fragment = geometry[i]
	}
	if err = damage.Restore(store); err != nil {
		return nil, err
	}
	return damage, nil
}

// Merge coplanar triangles. Validate the geometric half edges rather than
// the indices because UV seams and hard normals duplicate vertices.
func meshPlanes(m *gfx.MeshData) ([]plane, float32, error) {
	invalid := errors.New("rigid: expected a closed convex mesh with outward faces and at most 128 planes")
	if m == nil || m.Format > gfx.MeshPosNormalUVTangentUV1Color || len(m.Skin)+len(m.Morphs) != 0 || len(m.Indices) < 12 || len(m.Indices)%3 != 0 || len(m.Indices) > 3*65536 {
		return nil, 0, invalid
	}
	stride := m.Format.Floats()
	if len(m.Vertices)%stride != 0 {
		return nil, 0, invalid
	}
	points := make(map[vec]bool)
	edges := make(map[[2]vec]bool)
	var radius float32
	var faces []plane
	var tri [3]vec
	for i, k := range m.Indices {
		if uint64(k) >= uint64(len(m.Vertices)/stride) {
			return nil, 0, invalid
		}
		v := vec(m.Vertices[int(k)*stride:][:3])
		if !(dot(v, v) < 1e12) {
			return nil, 0, invalid
		}
		radius = max(radius, length(v))
		points[v] = true
		tri[i%3] = v
		if i%3 != 2 {
			continue
		}
		for j, p := range tri {
			edge := [2]vec{p, tri[(j+1)%3]}
			if edges[edge] {
				return nil, 0, invalid
			}
			edges[edge] = true
		}
		n := cross(sub(tri[1], tri[0]), sub(tri[2], tri[0]))
		if !(dot(n, n) > 1e-18) {
			return nil, 0, invalid
		}
		n = normalize(n)
		d := dot(n, v)
		duplicate := false
		for _, f := range faces {
			if x := sub(n, f.n); dot(x, x) < 1e-10 && mgl32.Abs(d-f.d) < radius*1e-5 {
				duplicate = true
				break
			}
		}
		if !duplicate {
			faces = append(faces, plane{n, d})
		}
		if len(faces) > 128 {
			return nil, 0, invalid
		}
	}
	if len(faces) < 4 {
		return nil, 0, invalid
	}
	for edge := range edges {
		if !edges[[2]vec{edge[1], edge[0]}] {
			return nil, 0, invalid
		}
	}
	for v := range points {
		for _, f := range faces {
			if dot(v, f.n)-f.d > radius*1e-5 {
				return nil, 0, invalid
			}
		}
	}
	return faces, radius, nil
}

// Capture updates the saved poses and velocities and drops retired debris.
func (d *Damage) Capture(store world.Store) error {
	next := make([]Debris, 0, len(d.Pieces))
	for _, p := range d.Pieces {
		e, alive := store.Lookup(p.ID)
		if !alive {
			continue
		}
		b, err := Read(store, e)
		if err != nil {
			return err
		}
		p.Transform, p.Motion = b.Transform, b.Motion
		next = append(next, p)
	}
	d.Pieces = next
	return nil
}

// Restore replaces the intact source in a freshly loaded cell. A failed
// spawn rolls back all fragments, leaving the original entity intact.
func (d *Damage) Restore(store world.Store) error {
	e, ok := store.Lookup(d.Source)
	if !ok || len(d.Pieces) > 64 {
		return errors.New("rigid: missing damage source or too many pieces")
	}
	seen := make(map[uuid.UUID]bool)
	for _, p := range d.Pieces {
		_, exists := store.Lookup(p.ID)
		badShape := p.Collider.Shape == physics.ShapeBox && !(min(p.Collider.HalfExtents[0], p.Collider.HalfExtents[1], p.Collider.HalfExtents[2]) > 0)
		badShape = badShape || p.Collider.Shape == physics.ShapeSphere && !(p.Collider.Radius > 0)
		if exists || badShape || p.ID == (uuid.UUID{}) || seen[p.ID] || !(p.Motion.Mass >= .001 && p.Motion.Mass <= math.MaxFloat32 && p.Volume > 0) ||
			p.Collider.Shape > physics.ShapeSphere || p.Collider.Trigger || p.Interior < 0 || p.Interior > len(p.Triangles) || len(p.Triangles) < 4 ||
			p.Transform.Scale != (vec{1, 1, 1}) || !unit(p.Transform.Rotation) {
			return errors.New("rigid: invalid or conflicting debris")
		}
		for _, v := range []vec{p.Transform.Position, p.Motion.LinearVelocity, p.Motion.AngularVelocity, p.Collider.HalfExtents} {
			if !(dot(v, v) <= math.MaxFloat32) {
				return errors.New("rigid: invalid debris state")
			}
		}
		for _, t := range p.Triangles {
			for _, v := range t {
				if !(dot(v, v) <= math.MaxFloat32) {
					return errors.New("rigid: invalid debris vertices")
				}
			}
		}
		seen[p.ID] = true
	}
	_, err := replaceBody(store, e, len(d.Pieces), func(i int) Debris { return d.Pieces[i] })
	return err
}

// MeshData builds a flat-shaded mesh with planar UVs in metres. The cut
// surface has its own submesh when both kinds of faces are present.
func (f Fragment) MeshData() gfx.MeshData {
	m := gfx.MeshData{Label: "debris", Format: gfx.MeshPosNormalUVTangent}
	var outer uint32
	for i, t := range f.Triangles {
		edge := t[1].Sub(t[0])
		n := edge.Cross(t[2].Sub(t[0]))
		if n.LenSqr() < 1e-18 {
			continue
		}
		n = n.Normalize()
		// All triangles on one clipped plane use the same chart.
		axis := vec{1, 0, 0}
		if mgl32.Abs(n[0]) > .9 {
			axis = vec{0, 1, 0}
		}
		u := n.Cross(axis).Normalize()
		v := n.Cross(u)
		for _, p := range t {
			m.Indices = append(m.Indices, uint32(len(m.Indices)))
			m.Vertices = append(m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2], p.Dot(u), p.Dot(v), u[0], u[1], u[2], 1)
		}
		if i < f.Interior {
			outer += 3
		}
	}
	if outer > 0 && outer < uint32(len(m.Indices)) {
		m.Submeshes = []gfx.IndexRange{{Count: outer}, {First: outer, Count: uint32(len(m.Indices)) - outer}}
	}
	return m
}

// Append draws the current pose of a live piece with the uploaded MeshData.
// Missing pieces have already been collected and produce no draws.
func (d Debris) Append(packet *gfx.FramePacket, store world.Store, mesh gfx.MeshID, exterior, cut gfx.MaterialID) {
	e, ok := store.Lookup(d.ID)
	if !ok {
		return
	}
	t, _ := store.Get(e, world.TransformComponentID).(*world.Transform)
	if t == nil {
		return
	}
	pose := t.Rotation.Mat4()
	pose.SetCol(3, t.Position.Vec4(1))
	draw := func(submesh uint32, mat gfx.MaterialID) {
		part := gfx.Instance{Entity: d.ID, Mesh: mesh, Submesh: submesh, Material: mat, Transform: pose, Color: mgl32.Vec4{1, 1, 1, 1}}
		part.TrackEntityMotion()
		packet.Instances = append(packet.Instances, part)
	}
	if d.Interior == 0 {
		draw(0, cut)
		return
	}
	draw(0, exterior)
	if d.Interior < len(d.Triangles) {
		draw(1, cut)
	}
}

// AppendDust adds the same one-shot burst to each fresh frame during the
// first 90 simulation ticks. A restored old impact does not fire again.
func (d *Damage) AppendDust(packet *gfx.FramePacket, seed uint32) {
	if packet.Tick < d.Tick || packet.Tick-d.Tick >= 90 {
		return
	}
	packet.GPUEmitters = append(packet.GPUEmitters, gfx.GPUEmitter{Seed: seed, Count: 48, Lifetime: 90, StartTick: d.Tick, Burst: true,
		Origin: d.Impact, Spread: vec{.09, .06, .09}, Velocity: vec{0, .65, 0}, Jitter: vec{1, .6, 1}, Acceleration: vec{0, -.38, 0},
		Start: mgl32.Vec2{.045, .045}, End: mgl32.Vec2{.34, .34}, Color: mgl32.Vec4{.48, .39, .28, .25}, DepthCollision: true})
}
