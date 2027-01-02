package store_test

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Mask the optional fast path to compare the same input with ordinary
// Spawn/Add. Different layouts, default fields and hierarchy all matter.
type rowByRow struct{ world.Store }

func TestArchetypeLoadMatchesIndividualAdds(t *testing.T) {
	types := worldtest.NewTypes()
	src := store.NewStore(types)
	for i := range 260 {
		e, err := src.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		add := func(id core.ComponentID) any {
			p, err := src.Add(e, id)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		if i%3 != 1 {
			add(world.TransformComponentID).(*world.Transform).Position[0] = float32(i)
			if i > 0 {
				add(world.ParentComponentID).(*world.Parent).Entity = worldtest.ID(0)
			}
		}
		if i%2 == 0 {
			add(worldtest.BodyComponentID).(*worldtest.Body).Health = float32(i % 100)
		}
	}
	src.Propagate()
	scene := world.Capture(src, core.ScenePersist)
	raw := world.AppendWorld(nil, src, core.SnapshotPersist)
	var state world.StateCopy
	state.Take(src, core.SnapshotPersist)
	for name, load := range map[string]func(world.Store) error{
		"scene":    func(s world.Store) error { _, err := world.Instantiate(s, scene, core.ScenePersist); return err },
		"snapshot": func(s world.Store) error { return world.LoadWorld(s, raw, core.SnapshotPersist) },
		"restore":  state.Restore,
	} {
		t.Run(name, func(t *testing.T) {
			fast, slow := store.NewStore(types), store.NewStore(types)
			if err := load(fast); err != nil {
				t.Fatal(err)
			}
			if err := load(rowByRow{slow}); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(world.AppendWorld(nil, fast, core.SnapshotPersist), world.AppendWorld(nil, slow, core.SnapshotPersist)) {
				t.Fatal("different snapshot")
			}
			for i := range fast.Len() {
				e, ref := fast.At(i), slow.At(i)
				if fast.ID(e) != slow.ID(ref) {
					t.Fatal("different ordering", i)
				}
				g, _ := fast.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
				h, _ := slow.Get(ref, world.GlobalTransformComponentID).(*world.GlobalTransform)
				if (g == nil) != (h == nil) || g != nil && *g != *h {
					t.Fatal("different global transform", i)
				}
			}
		})
	}
}
