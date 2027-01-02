package rigid

import (
	"errors"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// BreakBox splits a solid box into even slices along one local axis.
// Call between ticks, outside store iteration. The caller can use the new
// IDs to attach fragment meshes. Use Shatter for irregular fragments.
func BreakBox(store world.Store, e world.Entity, impacts []physics.ContactEvent, threshold float32, axis int, ids []uuid.UUID) (bool, error) {
	if axis < 0 || axis > 2 {
		return false, errors.New("rigid: invalid fracture axis")
	}
	parent, collider, hit, err := fractureSource(store, e, impacts, threshold, ids)
	if !hit || err != nil {
		return false, err
	}
	if collider.Shape != physics.ShapeBox {
		return false, errors.New("rigid: BreakBox requires a box")
	}
	count := float32(len(ids))
	extent := collider.HalfExtents[axis]
	step := 2 * extent / count
	collider.HalfExtents[axis] = step * .499
	parts := make([]pieceSpec, len(ids))
	for i, id := range ids {
		var offset vec
		offset[axis] = float32(step*(float32(i)+.5)) - extent
		parts[i] = pieceSpec{id, collider, offset, parent.Motion.Mass / count}
	}
	return spawnPieces(store, e, parent, parts)
}

func fractureSource(store world.Store, e world.Entity, impacts []physics.ContactEvent, threshold float32, ids []uuid.UUID) (Body, physics.Collider, bool, error) {
	if !(threshold > 0) || len(ids) < 2 || len(ids) > 64 {
		return Body{}, physics.Collider{}, false, errors.New("rigid: invalid fracture settings")
	}
	parent, err := Read(store, e)
	if err != nil {
		return Body{}, physics.Collider{}, false, err
	}
	hit := false
	for _, event := range impacts {
		if event.Phase == physics.TriggerEnter && event.Impulse >= threshold && (event.Body == parent.ID || event.Other == parent.ID) {
			hit = true
			break
		}
	}
	if !hit {
		return Body{}, physics.Collider{}, false, nil
	}
	source, ok := store.Get(e, physics.ColliderComponentID).(*physics.Collider)
	if !ok || source == nil || source.Shape > physics.ShapeCapsule || source.Trigger {
		return Body{}, physics.Collider{}, false, errors.New("rigid: fracture requires a solid primitive")
	}
	collider := *source
	collider.Center = vec{}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		_, exists := store.Lookup(id)
		if exists || seen[id] || id == (uuid.UUID{}) {
			return Body{}, physics.Collider{}, false, errors.New("rigid: fragment IDs must be unique and unused")
		}
		seen[id] = true
	}
	return parent, collider, true, nil
}

type pieceSpec struct {
	id       uuid.UUID
	collider physics.Collider
	offset   vec
	mass     float32
}

// Copy every component before Spawn, which can relocate store columns.
func spawnPieces(store world.Store, e world.Entity, parent Body, parts []pieceSpec) (bool, error) {
	for _, p := range parts {
		if !(p.mass >= .001) {
			return false, errors.New("rigid: fragments below minimum body mass")
		}
	}
	return replaceBody(store, e, len(parts), func(i int) Debris {
		return parts[i].debris(parent)
	})
}

func (f pieceSpec) debris(parent Body) Debris {
	transform := parent.Transform
	motion := parent.Motion
	motion.Sleeping = false
	motion.Mass = f.mass
	transform.Position, motion.LinearVelocity = parent.Point(add(parent.Center, f.offset))
	return Debris{Transform: transform, Motion: motion, Collider: f.collider, Fragment: Fragment{ID: f.id}}
}

func replaceBody(store world.Store, e world.Entity, count int, at func(int) Debris) (bool, error) {
	spawned := make([]world.Entity, 0, count)
	rollback := func(cause error) (bool, error) {
		for _, piece := range spawned {
			cause = errors.Join(cause, store.Destroy(piece))
		}
		return false, cause
	}
	for i := range count {
		f := at(i)
		piece, err := store.Spawn(f.ID)
		if err != nil {
			return rollback(err)
		}
		spawned = append(spawned, piece)
		for _, component := range [...]core.ComponentID{world.TransformComponentID, physics.ColliderComponentID, physics.RigidBodyComponentID} {
			value, err := store.Add(piece, component)
			if err != nil {
				return rollback(err)
			}
			switch dst := value.(type) {
			case *world.Transform:
				*dst = f.Transform
			case *physics.Collider:
				*dst = f.Collider
			case *physics.RigidBody:
				*dst = f.Motion
			}
		}
	}
	if err := store.Destroy(e); err != nil {
		return rollback(err)
	}
	return true, nil
}
