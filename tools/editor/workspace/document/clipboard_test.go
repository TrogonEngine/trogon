package document

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestCopyPasteReferences(t *testing.T) {
	a, root, orig := fixture(t)
	d := openRoom(t, a, root, false)
	child := uuid.MustParse("1faee284-1ae1-86cb-b362-d299c4288579")
	parent := move(0).Field.Entity
	check := func(id, want uuid.UUID) {
		t.Helper()
		st, _ := world.StoreOf(d.World())
		obj, ok := st.Lookup(id)
		if !ok || st.Get(obj, world.ParentComponentID).(*world.Parent).Entity != want {
			t.Fatalf("wrong parent for %s, want %s", id, want)
		}
	}
	one, err := d.Copy([]uuid.UUID{child})
	must(t, err)
	outside, err := d.Paste(one)
	must(t, err)
	check(outside[child], parent)
	both, err := d.Copy([]uuid.UUID{child, parent})
	must(t, err)
	inside, err := d.Paste(both)
	must(t, err)
	if inside[child] == child || inside[parent] == parent || inside[child] == outside[child] {
		t.Fatal("ID reused")
	}
	check(inside[child], inside[parent])
	must(t, d.Undo())
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	check(outside[child], parent)
	st, _ := world.StoreOf(d.World())
	if st.Len() != 3 {
		t.Fatal("replayed undo", st.Len())
	}
	must(t, d.Redo())
	check(inside[child], inside[parent])
	cmd := move(7)
	cmd.Field.Entity = inside[parent]
	must(t, d.Edit("Move pasted parent", cmd))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	check(inside[child], inside[parent])
	st, _ = world.StoreOf(d.World())
	obj, _ := st.Lookup(inside[parent])
	if st.Get(obj, world.TransformComponentID).(*world.Transform).Position[0] != 7 {
		t.Fatal("lost move")
	}
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	saved, err := d.Snapshot()
	must(t, err)
	if bytes.Count(saved, []byte("game.door")) != 2 {
		t.Fatalf("lost opaque component: %s", saved)
	}
	for range 3 {
		must(t, d.Undo())
	}
	after, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(after, orig) {
		t.Fatalf("undo mismatch: %s", after)
	}
	must(t, d.Close())
}
