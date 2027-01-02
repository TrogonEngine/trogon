package document

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// TestReplaceOneStep swaps a set of entities for another, one reusing a
// removed ID, as one undo step that also survives a journal replay.
func TestReplaceOneStep(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	entity := func(id uuid.UUID, x float32, tag string) world.SceneEntity {
		return world.SceneEntity{ID: id, Components: []world.SceneComponent{
			{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value([3]float32{x, 0, 0})}}},
			{Name: "game.tag", Raw: []byte(`{"tag":"` + tag + `"}`)},
		}}
	}
	a1, a2, b := uuid.NewV4(), uuid.NewV4(), uuid.NewV4()
	must(t, d.Replace("first", nil, []world.SceneEntity{entity(a1, 1, "a"), entity(a2, 2, "a")}))
	// An edit after the spawn must come back on undo of the replace.
	must(t, d.Edit("move", core.SetField(a1, world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 0, 0}))))
	before, err := d.Snapshot()
	must(t, err)

	must(t, d.Replace("second", []uuid.UUID{a1, a2, uuid.NewV4()}, []world.SceneEntity{entity(a1, 7, "b"), entity(b, 8, "b")}))
	after, err := d.Snapshot()
	must(t, err)
	if bytes.Contains(after, []byte(`"a"`)) || !bytes.Contains(after, []byte(`"b"`)) || len(d.OpaqueEntities("game.tag")) != 2 {
		t.Fatalf("replace:\n%s", after)
	}
	must(t, d.Undo())
	if now, _ := d.Snapshot(); !bytes.Equal(now, before) {
		t.Fatalf("one undo must restore the removed entities:\n%s", now)
	}
	must(t, d.Redo())
	if now, _ := d.Snapshot(); !bytes.Equal(now, after) {
		t.Fatal("redo must replace them again")
	}
	must(t, d.Close())
	r := openRoom(t, a, root, true)
	if now, _ := r.Snapshot(); !bytes.Equal(now, after) {
		t.Fatal("journal replay")
	}
	must(t, r.Undo())
	if now, _ := r.Snapshot(); !bytes.Equal(now, before) {
		t.Fatal("undo after replay")
	}
	if err := r.Replace("none", []uuid.UUID{b}, nil); err == nil {
		t.Fatal("replaced with nothing")
	}
}
