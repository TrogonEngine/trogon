package document

import (
	"bytes"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestArrange(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	st, _ := world.StoreOf(d.World())
	cs := []world.SceneComponent{{Name: "world.transform"}}
	var made []uuid.UUID
	for range 3 {
		id, err := d.Spawn("new", cs)
		must(t, err)
		made = append(made, id)
	}
	top := func() (ids []uuid.UUID) {
		for _, r := range d.row(uuid.UUID{}) {
			if slices.Contains(made, r.id) {
				ids = append(ids, r.id)
			}
		}
		return ids
	}
	if !slices.Equal(top(), made) {
		t.Fatal("new objects do not stand in the order they were made")
	}
	x, y, z := made[0], made[1], made[2]
	if _, err := d.Arrange([]uuid.UUID{z}, uuid.UUID{}, x); err != nil || !slices.Equal(top(), []uuid.UUID{z, x, y}) {
		t.Fatal(err, top())
	}
	if _, err := d.Arrange([]uuid.UUID{z, x}, uuid.UUID{}, uuid.UUID{}); err != nil || !slices.Equal(top(), []uuid.UUID{y, z, x}) {
		t.Fatal(err, top())
	}
	must(t, d.Undo())
	if !slices.Equal(top(), []uuid.UUID{z, x, y}) {
		t.Fatal("undo", top())
	}
	// Under a parent the objects keep their place in the world.
	parent := move(0).Field.Entity
	first := d.ChildIDs(parent)[0]
	obj, _ := st.Lookup(x)
	st.Propagate()
	before, _ := world.WorldTransform(st, obj)
	if _, err := d.Arrange([]uuid.UUID{x, y}, parent, first); err != nil || !slices.Equal(d.ChildIDs(parent), []uuid.UUID{x, y, first}) {
		t.Fatal(err, d.ChildIDs(parent))
	}
	obj, _ = st.Lookup(x)
	if after, _ := world.WorldTransform(st, obj); after.Position.Sub(before.Position).Len() > 1e-4 {
		t.Fatal("moved", before, after)
	}
	if _, err := d.Arrange([]uuid.UUID{x}, uuid.UUID{}, first); err == nil {
		t.Fatal("before an object of another parent")
	}
	for d.Undo() == nil {
	}
	snap, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(snap, base) {
		t.Fatal("undo does not bring the scene back")
	}
	must(t, d.Close())
}
