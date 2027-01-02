//god3:sim

package physics

import (
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// compoundBinding is immutable. Checkpoints can share the hulls and poses.
type compoundBinding struct {
	id       uuid.UUID
	parts    Compound
	authored CompoundShape
	half     vec3
	mass     MassProperties // for one kilogram, about the volume centroid
	sum      uint64
}

// SetCompound refines a solid box with convex parts in metres relative
// to its centre. Use unit scale and assign the returned HalfExtents to
// the collider. The box supplies broad-phase bounds. Mass properties,
// contacts, queries and sweeps use the parts. For world files use
// [Compound.Authored].
//
// Register before the next physics step. Registrations follow their stable
// ID across checkpoints. The next step drops IDs without a solid box
// collider. Call [RemoveCompound] before reusing an ID in the same tick.
// An invalid replacement leaves the previous registration intact.
func SetCompound(world physics.Space, id uuid.UUID, parts Compound) (mgl32.Vec3, error) {
	sp, ok := world.(*space)
	if !ok || sp == nil || id == (uuid.UUID{}) || len(parts) == 0 {
		return vec3{}, core.Codef(core.CodeInvalid, "physics: expected a plugin space, nonzero entity ID and convex parts")
	}
	c, err := buildCompound(id, parts)
	if err != nil {
		return vec3{}, err
	}
	i, found := sp.compoundIndex(id)
	if found {
		if sp.compounds[i].sum == c.sum && slices.EqualFunc(sp.compounds[i].parts, c.parts, samePart) {
			return c.half, nil
		}
		sp.compounds[i] = c
	} else {
		sp.compounds = slices.Insert(sp.compounds, i, c)
	}
	sp.compoundChanged = true
	return c.half, nil
}

func buildCompound(id uuid.UUID, parts Compound) (compoundBinding, error) {
	c := compoundBinding{id: id, parts: slices.Clone(parts)}
	hash := core.NewStateHasher(0)
	vector := func(v vec3) {
		for _, x := range v {
			hash.Float32(x)
		}
	}
	hash.Uint64(uint64(len(parts)))
	var scratch hullScratch
	var moments volumeMoments
	for i, p := range c.parts {
		q, valid := scratch.pose(p.Hull, p.Position, p.Rotation)
		if !valid {
			return compoundBinding{}, core.Codef(core.CodeInvalid, "physics: invalid convex part %d", i)
		}
		c.parts[i].Rotation = normQuat(p.Rotation)
		moments.addHull(q.points, p.Hull.faces)
		for _, v := range q.points {
			c.half = vmax(c.half, vmax(v, neg(v)))
		}
		vector(p.Position)
		vector(c.parts[i].Rotation.V)
		hash.Float32(c.parts[i].Rotation.W)
		hash.Uint64(uint64(len(p.Hull.points)))
		for _, v := range p.Hull.points {
			vector(v)
		}
		// Coplanar faces can be triangulated in different ways. Clipping
		// order affects which points the solver keeps on a wide patch.
		hash.Uint64(uint64(len(p.Hull.faces)))
		for _, f := range p.Hull.faces {
			hash.Uint64(uint64(f.a)<<16 | uint64(f.b)<<8 | uint64(f.c))
			vector(f.normal)
		}
	}
	if !(min(c.half[0], c.half[1], c.half[2]) > 0) || !finite(dot(c.half, c.half)) {
		return compoundBinding{}, core.Codef(core.CodeInvalid, "physics: invalid compound bounds")
	}
	mass, valid := moments.properties()
	if !valid {
		return compoundBinding{}, core.Codef(core.CodeInvalid, "physics: invalid compound mass properties")
	}
	c.mass, c.sum = mass, hash.Sum64()
	return c, nil
}

func samePart(a, b ConvexPart) bool {
	return a.Position == b.Position && a.Rotation == b.Rotation &&
		(a.Hull == b.Hull || slices.Equal(a.Hull.points, b.Hull.points) && slices.Equal(a.Hull.faces, b.Hull.faces))
}

// Look up each ID afresh as restoring a checkpoint can change entity handles.
func (p *Plugin) pruneCompounds() {
	sp := p.sp
	n := len(sp.compounds)
	sp.compounds = slices.DeleteFunc(sp.compounds, func(c compoundBinding) bool {
		e, ok := p.store.Lookup(c.id)
		if !ok {
			return true
		}
		col := p.cols.Get(e)
		return col == nil || col.Shape != physics.ShapeBox || col.Trigger
	})
	sp.compoundChanged = sp.compoundChanged || len(sp.compounds) != n
}

// RemoveCompound restores the ordinary box contacts on the next step.
// It returns whether a registration existed.
func RemoveCompound(world physics.Space, id uuid.UUID) bool {
	sp, ok := world.(*space)
	if !ok || sp == nil {
		return false
	}
	i, found := sp.compoundIndex(id)
	if found {
		sp.compounds = slices.Delete(sp.compounds, i, i+1)
		sp.compoundChanged = true
	}
	return found
}

func (sp *space) compoundIndex(id uuid.UUID) (int, bool) {
	return slices.BinarySearchFunc(sp.compounds, id, func(c compoundBinding, id uuid.UUID) int { return compareUUID(c.id, id) })
}

func (sp *space) parts(s *shape) Compound {
	if c := sp.compoundFor(s); c != nil {
		return c.parts
	}
	return nil
}

func (sp *space) compoundFor(s *shape) *compoundBinding {
	if len(sp.compounds) == 0 || !s.box || s.trigger || s.deck {
		return nil
	}
	i, ok := sp.compoundIndex(s.id)
	if !ok {
		return nil
	}
	c := &sp.compounds[i]
	// A changed proxy must never allow protruding parts to miss the
	// broad phase. Revert to its box if it no longer encloses them.
	if s.half[0] < c.half[0] || s.half[1] < c.half[1] || s.half[2] < c.half[2] {
		return nil
	}
	return c
}

func (sp *space) hashCompounds(h *core.StateHasher) {
	if len(sp.compounds) == 0 && !sp.compoundChanged {
		return
	}
	h.Uint64(uint64(len(sp.compounds)))
	for _, c := range sp.compounds {
		h.UUID(c.id)
		h.Uint64(c.sum)
	}
	if sp.compoundChanged {
		h.Uint64(1)
	} else {
		h.Uint64(0)
	}
}

// tensorMul applies a symmetric tensor to v. Principal tensors have no
// products and keep the plain diagonal arithmetic.
func tensorMul(diagonal, products, v vec3) vec3 {
	if products == (vec3{}) {
		return mul(diagonal, v)
	}
	return tensorProduct(diagonal, products, v)
}
