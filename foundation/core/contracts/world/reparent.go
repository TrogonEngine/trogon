package world

import (
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

// Compose places a local transform under a parent's world placement, as
// transform propagation does ([Store.Propagate]): the parent's scale
// scales the local position, its rotation turns it, its position offsets
// it; rotations multiply; scales multiply per axis. Translation, rotation
// and scale compose separately, so the result is always a
// translate-rotate-scale. Under a parent that is both non-uniformly scaled
// and rotated relative to the child, a matrix (affine) composition would
// shear the child instead, which this form cannot hold (blueprint §15.7;
// see [KeepWorld]). Every product is rounded to float32 explicitly
// (convention D2), so every backend gets the same bits.
func Compose(parent GlobalTransform, local Transform) GlobalTransform {
	v := mgl32.Vec3{
		float32(parent.Scale[0] * local.Position[0]),
		float32(parent.Scale[1] * local.Position[1]),
		float32(parent.Scale[2] * local.Position[2]),
	}
	return GlobalTransform{
		Position: parent.Position.Add(rotate(parent.Rotation, v)),
		Rotation: mulQuat(parent.Rotation, local.Rotation),
		Scale: mgl32.Vec3{
			float32(parent.Scale[0] * local.Scale[0]),
			float32(parent.Scale[1] * local.Scale[1]),
			float32(parent.Scale[2] * local.Scale[2]),
		},
	}
}

// ShearTolerance is the largest shear residual a keep-world reparent
// treats as none: above it, [Reparent.Warnings] reports "shear_residual".
// It is well above float32 rounding (about 1e-7) and well below a visible
// shear (1e-4 is a skew of about 0.006 degrees).
const ShearTolerance = 1e-4

// KeepWorld returns the local transform that keeps an entity at world
// placement w under a parent at world placement parent, and the shear
// residual of the result.
//
// The local transform is exact for the engine's composition ([Compose]):
// propagating it under the parent gives w again, up to float32 rounding,
// so the entity does not move. It is the inverse of Compose: position
// = parent rotation⁻¹ · (w.position − parent position) ÷ parent scale,
// rotation = parent rotation⁻¹ · w.rotation, scale = w.scale ÷ parent
// scale, per axis.
//
// The shear residual measures what a translate-rotate-scale cannot hold
// (blueprint §15.7, "Keep-world reparent under a non-uniformly scaled,
// rotated parent"). Under matrix composition the local linear part that
// keeps the entity's world matrix is A = S(parent scale)⁻¹ · R(local
// rotation) · S(w.scale). A is a rotation times a per-axis scale exactly
// when the images of the three local axes under A stay perpendicular. The residual is the largest |cos θ| between two of
// those images: the sine of the largest shear angle, a pure number from
// 0 (representable; always so for a uniformly scaled parent, or one whose
// scale axes the local rotation maps onto each other) towards 1 (fully
// sheared). For example, a parent scaled (2, 1, 1) and a child turned 45°
// about z relative to it gives 0.6: the child's x and y axes would meet at
// 53.13° instead of 90°. Axes of zero scale are left out. A residual above
// [ShearTolerance] means a matrix-composing reader of the hierarchy (an
// exporter, a DCC tool) sees the entity sheared by that much, and later
// changes to the parent's scale skew it differently than they would in an
// affine hierarchy.
//
// A parent world scale of 0 on any axis cannot be inverted and fails with
// core.CodeInvalid.
func KeepWorld(parent, w GlobalTransform) (Transform, float64, error) {
	ps := parent.Scale
	for i := range 3 {
		if ps[i] == 0 {
			return Transform{}, 0, core.Codef(core.CodeInvalid, "the new parent's world scale is 0 on axis %d: no local transform keeps the entity's place", i)
		}
	}
	inv := parent.Rotation.Conjugate()
	d := mgl32.Vec3{
		float32(w.Position[0] - parent.Position[0]),
		float32(w.Position[1] - parent.Position[1]),
		float32(w.Position[2] - parent.Position[2]),
	}
	d = rotate(inv, d)
	local := Transform{
		Position: mgl32.Vec3{float32(d[0] / ps[0]), float32(d[1] / ps[1]), float32(d[2] / ps[2])},
		Rotation: mulQuat(inv, w.Rotation),
		Scale:    mgl32.Vec3{float32(w.Scale[0] / ps[0]), float32(w.Scale[1] / ps[1]), float32(w.Scale[2] / ps[2])},
	}
	// Rounding can push a component of a unit quaternion just past 1;
	// the schema bounds rotation components to [-1, 1].
	local.Rotation.W = min(max(local.Rotation.W, -1), 1)
	for i := range 3 {
		local.Rotation.V[i] = min(max(local.Rotation.V[i], -1), 1)
	}
	return local, shearResidual(ps, local.Rotation, w.Scale), nil
}

// shearResidual returns the largest |cos| between the images of the local
// axes under S(ps)⁻¹ · R(q), leaving out axes whose world scale is 0. A
// per-column scale does not change the angles, so the local scale is not
// needed beyond its zeros. It is a report, not simulation state, so it
// computes in float64.
func shearResidual(ps mgl32.Vec3, q mgl32.Quat, ws mgl32.Vec3) float64 {
	w, x, y, z := float64(q.W), float64(q.V[0]), float64(q.V[1]), float64(q.V[2])
	if n := math.Sqrt(w*w + x*x + y*y + z*z); n > 0 {
		w, x, y, z = w/n, x/n, y/n, z/n
	}
	r := [3][3]float64{
		{1 - 2*(y*y+z*z), 2 * (x*y - w*z), 2 * (x*z + w*y)},
		{2 * (x*y + w*z), 1 - 2*(x*x+z*z), 2 * (y*z - w*x)},
		{2 * (x*z - w*y), 2 * (y*z + w*x), 1 - 2*(x*x+y*y)},
	}
	var col [3][3]float64 // col[i] is the image of local axis i
	for i := range 3 {
		for row := range 3 {
			col[i][row] = r[row][i] / float64(ps[row])
		}
	}
	worst := 0.0
	for i := range 3 {
		for j := i + 1; j < 3; j++ {
			if ws[i] == 0 || ws[j] == 0 {
				continue
			}
			a, b := col[i], col[j]
			dot := a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
			na := math.Sqrt(a[0]*a[0] + a[1]*a[1] + a[2]*a[2])
			nb := math.Sqrt(b[0]*b[0] + b[1]*b[1] + b[2]*b[2])
			if c := math.Abs(dot) / (na * nb); c > worst {
				worst = c
			}
		}
	}
	return worst
}

// WorldTransform returns e's world placement as [Store.Propagate] computes
// it, from the world.transform chain and [Compose], without propagating:
// it reads the current local transforms, so it is up to date even when
// the stored world.global_transform is not. An entity whose parent is
// missing or has no world.transform, or that is part of a parent cycle, is
// a root. It reports false for an entity without a world.transform.
func WorldTransform(s Store, e Entity) (GlobalTransform, bool) {
	local, _ := s.Get(e, TransformComponentID).(*Transform)
	if local == nil {
		return GlobalTransform{}, false
	}
	parent, _ := s.Get(e, ParentComponentID).(*Parent)
	if parent == nil {
		return GlobalTransform{Position: local.Position, Rotation: local.Rotation, Scale: local.Scale}, true
	}

	// No structural edits occur during the walk, so Get's pointers remain
	// valid until composition finishes. Keep short paths on the stack.
	type step struct {
		entity Entity
		local  *Transform
	}
	chain := make([]step, 1, 16)
	chain[0] = step{e, local}
walk:
	for parent != nil {
		p, ok := s.Lookup(parent.Entity)
		if !ok {
			break
		}
		for i := range chain {
			if chain[i].entity == p {
				// Members of a cycle are roots, including the first one we met.
				chain = chain[:i+1]
				break walk
			}
		}
		tr, _ := s.Get(p, TransformComponentID).(*Transform)
		if tr == nil {
			break
		}
		chain = append(chain, step{p, tr})
		parent, _ = s.Get(p, ParentComponentID).(*Parent)
	}
	top := chain[len(chain)-1].local
	g := GlobalTransform{Position: top.Position, Rotation: top.Rotation, Scale: top.Scale}
	for i := len(chain) - 2; i >= 0; i-- {
		g = Compose(g, *chain[i].local)
	}
	return g, true
}

// Reparent is a keep-world reparent, planned by [PlanReparent]: the
// entity's new parent link and the local transform that keeps its world
// placement there.
type Reparent struct {
	Entity uuid.UUID
	// Parent is the new parent; the nil UUID makes the entity a root.
	Parent uuid.UUID
	// Local is the entity's new world.transform.
	Local Transform
	// ShearResidual is the shear the local transform cannot hold; see
	// [KeepWorld] for the metric.
	ShearResidual float64
}

// Warning is something an operation did that the caller should know
// about, though it succeeded.
type Warning struct {
	// Code is a stable code: "shear_residual".
	Code   string
	Entity uuid.UUID
	// Size is the warning's magnitude, in the unit its code defines (for
	// shear_residual, the metric of [KeepWorld]).
	Size   float64
	Detail string
}

// Warnings returns a "shear_residual" warning when the residual is above
// [ShearTolerance], and nothing otherwise.
func (r Reparent) Warnings() []Warning {
	if r.ShearResidual <= ShearTolerance {
		return nil
	}
	return []Warning{{
		Code: "shear_residual", Entity: r.Entity, Size: r.ShearResidual,
		Detail: fmt.Sprintf("the new parent is scaled non-uniformly and rotated relative to the entity: the entity keeps its place, but a translate-rotate-scale cannot hold the shear of an affine hierarchy (largest axis |cos| %.4g)", r.ShearResidual),
	}}
}

// PlanReparent plans moving e under parent (the nil UUID for a root) so
// that it keeps its world placement, without changing s. It fails with
// core.CodeNotFound for a dead entity or a missing parent, and
// core.CodeInvalid for an entity without a world.transform, a parent that
// is the entity or one of its descendants, or a parent whose world scale
// is 0 on an axis. A parent without a world.transform is not a hierarchy
// parent (the entity propagates as a root), so the local transform is the
// world placement.
func PlanReparent(s Store, e Entity, parent uuid.UUID) (Reparent, error) {
	if !s.Alive(e) {
		return Reparent{}, core.Codef(core.CodeNotFound, "the entity to reparent is not alive")
	}
	id := s.ID(e)
	w, ok := WorldTransform(s, e)
	if !ok {
		return Reparent{}, core.Codef(core.CodeInvalid, "entity %s has no world.transform: there is no world placement to keep", id)
	}
	r := Reparent{Entity: id, Parent: parent}
	pg := IdentityGlobal()
	if parent != (uuid.UUID{}) {
		p, ok := s.Lookup(parent)
		if !ok {
			return Reparent{}, core.Codef(core.CodeNotFound, "parent %s does not exist", parent)
		}
		// The parent's stored chain must not pass through e.
		seen := map[uuid.UUID]bool{}
		for a := parent; a != (uuid.UUID{}) && !seen[a]; {
			if a == id {
				return Reparent{}, core.Codef(core.CodeInvalid, "reparenting %s under %s would make a cycle", id, parent)
			}
			seen[a] = true
			ae, ok := s.Lookup(a)
			if !ok {
				break
			}
			pl, _ := s.Get(ae, ParentComponentID).(*Parent)
			if pl == nil {
				break
			}
			a = pl.Entity
		}
		if g, ok := WorldTransform(s, p); ok {
			pg = g
		}
	}
	local, res, err := KeepWorld(pg, w)
	if err != nil {
		return Reparent{}, err
	}
	r.Local, r.ShearResidual = local, res
	return r, nil
}

// ApplyReparent sets the entity's parent link and world.transform as
// planned and tells the store its hierarchy changed. It is a structural
// change (it may add or remove world.parent): never call it during
// [Store.Each]. It writes the store directly, which suits play worlds and
// tools; in an edit world authored data changes through commands, so send
// the parent and the local transform as commands instead.
func ApplyReparent(s Store, r Reparent) error {
	e, ok := s.Lookup(r.Entity)
	if !ok {
		return core.Codef(core.CodeNotFound, "entity %s does not exist", r.Entity)
	}
	tr, _ := s.Get(e, TransformComponentID).(*Transform)
	if tr == nil {
		return core.Codef(core.CodeInvalid, "entity %s has no world.transform", r.Entity)
	}
	switch {
	case r.Parent == (uuid.UUID{}):
		if s.Has(e, ParentComponentID) {
			if err := s.Remove(e, ParentComponentID); err != nil {
				return err
			}
		}
	case !s.Has(e, ParentComponentID):
		if _, err := s.Add(e, ParentComponentID); err != nil {
			return err
		}
	}
	if r.Parent != (uuid.UUID{}) {
		s.Get(e, ParentComponentID).(*Parent).Entity = r.Parent
	}
	*s.Get(e, TransformComponentID).(*Transform) = r.Local
	s.Touch()
	s.HierarchyChanged()
	return nil
}

// rotate rotates v by the unit quaternion q: v + w*t + cross(q.v, t) with
// t = 2*cross(q.v, v), rounded as transform propagation rounds it.
func rotate(q mgl32.Quat, v mgl32.Vec3) mgl32.Vec3 {
	t := cross(q.V, v)
	t = mgl32.Vec3{float32(2 * t[0]), float32(2 * t[1]), float32(2 * t[2])}
	c := cross(q.V, t)
	return mgl32.Vec3{
		float32(v[0] + float32(q.W*t[0]) + c[0]),
		float32(v[1] + float32(q.W*t[1]) + c[1]),
		float32(v[2] + float32(q.W*t[2]) + c[2]),
	}
}

func cross(a, b mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{
		float32(float32(a[1]*b[2]) - float32(a[2]*b[1])),
		float32(float32(a[2]*b[0]) - float32(a[0]*b[2])),
		float32(float32(a[0]*b[1]) - float32(a[1]*b[0])),
	}
}

// mulQuat returns the Hamilton product a*b.
func mulQuat(a, b mgl32.Quat) mgl32.Quat {
	return mgl32.Quat{
		W: float32(float32(a.W*b.W) - float32(a.V[0]*b.V[0]) - float32(a.V[1]*b.V[1]) - float32(a.V[2]*b.V[2])),
		V: mgl32.Vec3{
			float32(float32(a.W*b.V[0]) + float32(a.V[0]*b.W) + float32(a.V[1]*b.V[2]) - float32(a.V[2]*b.V[1])),
			float32(float32(a.W*b.V[1]) - float32(a.V[0]*b.V[2]) + float32(a.V[1]*b.W) + float32(a.V[2]*b.V[0])),
			float32(float32(a.W*b.V[2]) + float32(a.V[0]*b.V[1]) - float32(a.V[1]*b.V[0]) + float32(a.V[2]*b.W)),
		},
	}
}
