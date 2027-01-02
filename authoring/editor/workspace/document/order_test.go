package document

import (
	"bytes"
	"os"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestInsertChildJournal(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	parent := move(0).Field.Entity
	first := d.ChildIDs(parent)
	if len(first) != 1 {
		t.Fatal(first)
	}
	before := first[0]
	check := func(ids ...uuid.UUID) {
		t.Helper()
		if rows := d.ChildIDs(parent); !slices.Equal(rows, ids) {
			t.Fatal(rows, ids)
		}
	}
	cs := []world.SceneComponent{{Name: "world.transform"}}
	front, err := d.InsertChild("front", parent, before, cs)
	must(t, err)
	check(front, before)
	must(t, d.Undo())
	check(before)
	snap, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(snap, base) || d.Dirty() {
		t.Fatal("changed legacy children")
	}
	must(t, d.Redo())
	back, err := d.InsertChild("back", parent, uuid.UUID{}, cs)
	must(t, err)
	middle, err := d.InsertChild("middle", parent, before, cs)
	must(t, err)
	check(front, middle, before, back)
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	check(front, middle, before, back)
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	check(front, middle, before, back)
	rev := d.Revision()
	for _, tc := range []struct {
		parent, before uuid.UUID
		cs             []world.SceneComponent
	}{
		{uuid.UUID{}, before, cs}, {parent, parent, cs}, {before, back, cs},
		{parent, before, []world.SceneComponent{{Name: "world.parent"}}},
		{parent, before, []world.SceneComponent{{Name: "world.sibling_order"}}},
	} {
		if id, err := d.InsertChild("invalid", tc.parent, tc.before, tc.cs); err == nil || id != (uuid.UUID{}) || d.Revision() != rev || d.Dirty() {
			t.Fatal(tc, id, err)
		}
	}
}

// Simulate two editors opening the same base without sharing a journal.
// A normal save automatically merges the independent inserts. The local
// child must remain first regardless of the random UUIDs or save order.
func TestInsertChildConcurrent(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		a, root, _ := fixture(t)
		b, other, _ := fixture(t)
		local := openRoom(t, a, root, false)
		remote := openRoom(t, b, other, false)
		parent := move(0).Field.Entity
		before := local.ChildIDs(parent)[0]
		insert := func(d *Document) uuid.UUID {
			id, err := d.InsertChild("add", parent, before, []world.SceneComponent{{Name: "world.transform"}})
			must(t, err)
			return id
		}
		x, y := insert(local), insert(remote)
		if reverse {
			local, remote = remote, local
			x, y = y, x
		}
		incoming, err := remote.Snapshot()
		must(t, err)
		must(t, os.WriteFile(local.path, incoming, 0600))
		must(t, local.Save())
		want := []uuid.UUID{x, y, before}
		if got := local.ChildIDs(parent); !slices.Equal(got, want) || local.Dirty() {
			t.Fatal("merge", got, want)
		}
		snap, err := local.Snapshot()
		must(t, err)
		disk, err := os.ReadFile(local.path)
		must(t, err)
		if !bytes.Equal(snap, disk) {
			t.Fatal("merged world differs from disk")
		}
	}
}
