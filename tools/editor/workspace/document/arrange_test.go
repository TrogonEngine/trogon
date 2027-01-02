package document

import (
	"bytes"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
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

// A copy has the order key of its original. Other objects still fit between the
// two, and between two copies.
func TestArrangeBesideCopies(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	parent := move(0).Field.Entity
	for _, under := range []uuid.UUID{{}, parent} {
		var made []uuid.UUID
		for range 3 {
			id, err := d.Spawn("new", []world.SceneComponent{{Name: "world.transform"}})
			must(t, err)
			made = append(made, id)
		}
		x, y, z := made[0], made[1], made[2]
		_, err := d.Arrange([]uuid.UUID{x, y, z}, under, uuid.UUID{})
		must(t, err)
		clip, err := d.Copy([]uuid.UUID{x})
		must(t, err)
		var copies []uuid.UUID
		for range 3 {
			ids, err := d.Paste(clip)
			must(t, err)
			copies = append(copies, ids[x])
		}
		made = append(made, copies...)
		order := func() (ids []uuid.UUID) {
			for _, r := range d.row(under) {
				if slices.Contains(made, r.id) {
					ids = append(ids, r.id)
				}
			}
			return ids
		}
		c := order()[1:4] // the copies, by ID
		before := order()
		if !slices.Equal(before, []uuid.UUID{x, c[0], c[1], c[2], y, z}) {
			t.Fatal("the copies do not follow their original", before)
		}
		c = slices.Clone(c)
		if _, err := d.Arrange([]uuid.UUID{z, y}, under, c[1]); err != nil || !slices.Equal(order(), []uuid.UUID{x, c[0], z, y, c[1], c[2]}) {
			t.Fatal(err, order())
		}
		must(t, d.Undo())
		if !slices.Equal(order(), before) {
			t.Fatal("undo", order())
		}
		// Twice at the same place, and a copy itself.
		for _, id := range []uuid.UUID{y, z} {
			_, err := d.Arrange([]uuid.UUID{id}, under, c[0])
			must(t, err)
		}
		_, err = d.Arrange([]uuid.UUID{c[2]}, under, c[1])
		must(t, err)
		if !slices.Equal(order(), []uuid.UUID{x, y, z, c[0], c[2], c[1]}) {
			t.Fatal(order())
		}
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
