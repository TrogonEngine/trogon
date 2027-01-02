package document

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// Group and Ungroup keep every place in the world, are one step each, and
// refuse what they cannot take apart without loss.
func TestGroupAndUngroup(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	parent, one, two, lone := worldtest.ID(501), worldtest.ID(502), worldtest.ID(503), worldtest.ID(504)
	must(t, d.Replace("Add", nil, []world.SceneEntity{crate(parent, 10, uuid.UUID{}), crate(one, 1, parent), crate(two, 3, parent), crate(lone, -4, uuid.UUID{})}))
	st, _ := world.StoreOf(d.World())
	x := func(id uuid.UUID) float32 {
		t.Helper()
		obj, ok := st.Lookup(id)
		if !ok {
			t.Fatal("gone", id)
		}
		pose, _ := world.WorldTransform(st, obj)
		return pose.Position[0]
	}
	places := func() {
		t.Helper()
		if x(one) != 11 || x(two) != 13 || x(lone) != -4 {
			t.Fatal("moved", x(one), x(two), x(lone))
		}
	}
	snapshot := func() []byte {
		t.Helper()
		b, err := d.Snapshot()
		must(t, err)
		return b
	}
	places()
	before := snapshot()

	inner, err := d.Group("Pair", []uuid.UUID{one, two})
	must(t, err)
	if parentID(st, inner) != parent || parentID(st, one) != inner || x(inner) != 12 {
		t.Fatal("inner group", parentID(st, inner), x(inner))
	}
	places()
	outer, err := d.Group("All", []uuid.UUID{inner, one, lone}) // one hangs from inner
	must(t, err)
	if parentID(st, outer) != (uuid.UUID{}) || parentID(st, one) != inner || parentID(st, inner) != outer {
		t.Fatal("outer group")
	}
	places()
	grouped := snapshot()
	children, err := d.Ungroup([]uuid.UUID{outer, inner})
	must(t, err)
	if len(children) != 3 || parentID(st, one) != (uuid.UUID{}) || holds(d, inner) || holds(d, outer) {
		t.Fatal("ungroup", children)
	}
	places()
	must(t, d.Undo())
	if !bytes.Equal(grouped, snapshot()) {
		t.Fatal("undo of ungroup")
	}
	must(t, d.Undo())
	must(t, d.Undo())
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("undo of group")
	}

	if _, err := d.Group("None", nil); err == nil {
		t.Fatal("grouped nothing")
	}
	if _, err := d.Ungroup([]uuid.UUID{lone}); err == nil {
		t.Fatal("ungrouped an object without children")
	}
	inner, err = d.Group("Pair", []uuid.UUID{one, two})
	must(t, err)
	entities, err := d.Capture([]uuid.UUID{one})
	must(t, err)
	entities[0].Components = append(entities[0].Components, world.SceneComponent{Name: "world.editor_info", Fields: []world.SceneField{{ID: 3, Value: core.BoolValue(true)}}})
	must(t, d.Replace("Lock", []uuid.UUID{one}, entities))
	before = snapshot()
	if _, err := d.Ungroup([]uuid.UUID{inner}); err == nil {
		t.Fatal("moved a locked child")
	}
	if _, err := d.Group("Again", []uuid.UUID{one}); err == nil {
		t.Fatal("grouped a locked object")
	}
	if !bytes.Equal(before, snapshot()) {
		t.Fatal("a refusal changed the scene")
	}
}
