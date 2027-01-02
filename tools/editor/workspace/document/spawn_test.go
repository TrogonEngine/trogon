package document

import (
	"bytes"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// TestSpawnAllOneStep adds entities with an opaque component as one step,
// and survives a journal replay with the same IDs.
func TestSpawnAllOneStep(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	before, err := d.Snapshot()
	must(t, err)
	entity := func(x float32, tag string) []world.SceneComponent {
		return []world.SceneComponent{
			{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value([3]float32{x, 0, 0})}}},
			{Name: "game.tag", Raw: []byte(`{"tag":"` + tag + `"}`)},
		}
	}
	ids, err := d.SpawnAll("bake", [][]world.SceneComponent{entity(1, "a"), entity(2, "b"), entity(3, "c")})
	must(t, err)
	tagged := d.OpaqueEntities("game.tag")
	if len(ids) != 3 || !slices.IsSortedFunc(tagged, uuid.UUID.Compare) || len(tagged) != 3 {
		t.Fatal(ids, tagged)
	}
	for _, id := range ids {
		if !slices.Contains(tagged, id) {
			t.Fatal("missing opaque component", id)
		}
	}
	after, err := d.Snapshot()
	must(t, err)
	if !bytes.Contains(after, []byte(`"game.tag"`)) {
		t.Fatalf("opaque component not saved:\n%s", after)
	}
	must(t, d.Undo())
	if now, _ := d.Snapshot(); !bytes.Equal(now, before) || len(d.OpaqueEntities("game.tag")) != 0 {
		t.Fatal("one undo must remove every spawned entity")
	}
	must(t, d.Redo())
	if now, _ := d.Snapshot(); !bytes.Equal(now, after) {
		t.Fatal("redo must restore the same entities")
	}
	must(t, d.Close())
	r := openRoom(t, a, root, true)
	if now, _ := r.Snapshot(); !bytes.Equal(now, after) {
		t.Fatal("journal replay")
	}
	if _, err := r.SpawnAll("none", nil); err == nil {
		t.Fatal("spawned nothing")
	}
}
