//god3:sim

package physics

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock schema.lock

// CompoundShape stores the local parts of a solid, unit-scale box collider.
// Counts partitions Points in part order. Positions and rotations are local
// to the box centre. Use Compound.Authored to build these immutable arrays.
//
//god3:component name=physics.compound id=123 version=1
type CompoundShape struct {
	Counts    core.Array `god3:"id=1,name=counts,class=authored,element=uint,items=1024,min=4,max=64"`
	Points    core.Array `god3:"id=2,name=points,class=authored,element=vec3,items=65536"`
	Positions core.Array `god3:"id=3,name=positions,class=authored,element=vec3,items=1024"`
	Rotations core.Array `god3:"id=4,name=rotations,class=authored,element=quat,items=1024"`
}

func defaultCompoundShape() CompoundShape {
	counts, _ := core.NewArray(core.KindUint, nil)
	points, _ := core.NewArray(core.KindVec3, nil)
	rotations, _ := core.NewArray(core.KindQuat, nil)
	return CompoundShape{counts, points, points, rotations}
}

// Authored builds a component for scene and binary world saves. Put it on
// the same entity as the collider and use the returned half extents.
func (parts Compound) Authored() (CompoundShape, vec3, error) {
	var out CompoundShape
	if len(parts) > 1024 {
		return out, vec3{}, core.Codef(core.CodeInvalid, "physics: too many parts")
	}
	binding, err := buildCompound(uuid.UUID{}, parts)
	if err != nil {
		return out, vec3{}, err
	}
	var counts, points, positions, rotations []core.Value
	for _, p := range parts {
		counts = append(counts, core.UintValue(uint64(len(p.Hull.source))))
		for _, v := range p.Hull.source {
			points = append(points, core.Vec3Value(v))
		}
		positions = append(positions, core.Vec3Value(p.Position))
		q := p.Rotation
		rotations = append(rotations, core.QuatValue([4]float32{q.V[0], q.V[1], q.V[2], q.W}))
	}
	if out.Counts, err = core.NewArray(core.KindUint, counts); err != nil {
		return CompoundShape{}, vec3{}, err
	}
	if out.Points, err = core.NewArray(core.KindVec3, points); err != nil {
		return CompoundShape{}, vec3{}, err
	}
	if out.Positions, err = core.NewArray(core.KindVec3, positions); err != nil {
		return CompoundShape{}, vec3{}, err
	}
	if out.Rotations, err = core.NewArray(core.KindQuat, rotations); err != nil {
		return CompoundShape{}, vec3{}, err
	}
	return out, binding.half, nil
}

// Parts validates the parallel arrays and rebuilds the original hull topology.
func (c CompoundShape) Parts() (Compound, error) {
	n := c.Counts.Len()
	if n == 0 || n > 1024 || n != c.Positions.Len() || n != c.Rotations.Len() || c.Counts.Element() != core.KindUint || c.Points.Element() != core.KindVec3 || c.Positions.Element() != core.KindVec3 || c.Rotations.Element() != core.KindQuat {
		return nil, core.Codef(core.CodeInvalid, "physics: invalid compound arrays")
	}
	parts := make(Compound, n)
	at := 0
	var pts [MaxConvexPoints]vec3
	for i := range parts {
		count := c.Counts.At(i).Uint()
		if count < 4 || count > MaxConvexPoints || at+int(count) > c.Points.Len() {
			return nil, core.Codef(core.CodeInvalid, "physics: invalid point count for part %d", i)
		}
		for k := range int(count) {
			pts[k] = c.Points.At(at + k).Vec3()
		}
		at += int(count)
		h, err := NewConvexHull(pts[:count])
		if err != nil {
			return nil, err
		}
		q := c.Rotations.At(i).Quat()
		parts[i] = ConvexPart{Hull: h, Position: c.Positions.At(i).Vec3(), Rotation: quat{V: vec3{q[0], q[1], q[2]}, W: q[3]}}
	}
	if at != c.Points.Len() {
		return nil, core.Codef(core.CodeInvalid, "physics: extra compound points")
	}
	return parts, nil
}

func (sp *space) syncCompound(id uuid.UUID, c *physics.Collider, data *CompoundShape) {
	if c.Trigger || c.Shape != physics.ShapeBox {
		return
	}
	if i, ok := sp.compoundIndex(id); ok {
		prev := sp.compounds[i].authored
		if data == nil {
			if prev != (CompoundShape{}) {
				RemoveCompound(sp, id)
			}
			return
		}
		if prev == *data && prev != (CompoundShape{}) {
			return
		}
	}
	if data == nil {
		return
	}
	parts, err := data.Parts()
	if err == nil {
		_, err = SetCompound(sp, id, parts)
	}
	if err != nil {
		RemoveCompound(sp, id)
		sp.d.refuse(id, err.Error())
		return
	}
	i, _ := sp.compoundIndex(id)
	sp.compounds[i].authored = *data
}
