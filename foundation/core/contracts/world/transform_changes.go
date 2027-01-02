package world

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// StructuralChanges lets a reader keep entity handles across field writes.
// It says nothing about the values of components or the lifetime of pointers.
type StructuralChanges interface {
	// StructureChangedSince reports whether an entity or component could
	// have been added or removed since a Changes value from this store.
	StructureChangedSince(since uint64) bool
}

// TransformChanges is an optional Store capability for incremental readers
// of propagated world poses. It does not change the meaning of Store.Changes.
type TransformChanges interface {
	// TouchTransform counts a local Transform write. Changes to global
	// poses, including descendants, are recorded separately by Propagate.
	TouchTransform()
	// ChangedTransforms appends IDs whose GlobalTransform changed since a
	// Store.Changes value from this store. IDs may repeat. Call once at
	// the current counter to start tracking. On a structural edit, another
	// component write or missed history it returns dst unchanged and false.
	// Readers must then refresh their entire snapshot. Previous poses may
	// advance without any change and need separate interpolation tracking.
	ChangedTransforms(since uint64, dst []uuid.UUID) ([]uuid.UUID, bool)
}

func touchComponent(s Store, id core.ComponentID) {
	if id == TransformComponentID {
		if t, ok := s.(TransformChanges); ok {
			t.TouchTransform()
			return
		}
	}
	s.Touch()
}
