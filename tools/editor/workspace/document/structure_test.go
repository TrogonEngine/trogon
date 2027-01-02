package document

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func at(id uuid.UUID, x float32) core.Command {
	return core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 0, 0}))
}

func crate(id uuid.UUID, x float32, parent uuid.UUID) world.SceneEntity {
	e := world.SceneEntity{ID: id, Components: []world.SceneComponent{
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value([3]float32{x, 0, 0})}}},
	}}
	if parent != (uuid.UUID{}) {
		e.Components = append(e.Components, world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(parent)}}})
	}
	return e
}

func holds(d *Document, id uuid.UUID) bool {
	st, _ := world.StoreOf(d.World())
	_, ok := st.Lookup(id)
	return ok
}

// TestStructuralBatch: one agent batch that adds, rebuilds, removes and
// writes fields is one step for undo, redo, recovery and history.undo.
func TestStructuralBatch(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	old, box := uuid.NewV4(), uuid.NewV4()
	tagged := crate(old, 1, uuid.UUID{})
	tagged.Components = append(tagged.Components, world.SceneComponent{Name: "game.tag", Raw: []byte(`{"tag":"old"}`)})
	gone := crate(uuid.NewV4(), 2, uuid.UUID{})
	must(t, d.Replace("crates", nil, []world.SceneEntity{tagged, gone}))
	before := snapshot(t, d)

	b := Batch{AgentID: "a", IdempotencyKey: "k", SessionID: 1, Label: "rebuild",
		Put: []world.SceneEntity{crate(old, 3, box), crate(box, 4, uuid.UUID{})}, Remove: []uuid.UUID{gone.ID},
		Commands: []core.Command{at(box, 5), move(6)}}
	res, err := d.ApplyBatch(b)
	must(t, err)
	if len(res.Minted) != 1 || res.Minted[0] != box || position(d) != 6 || holds(d, gone.ID) {
		t.Fatal(res, position(d))
	}
	after := snapshot(t, d)
	if !bytes.Contains(after, []byte(`"tag": "old"`)) {
		t.Fatalf("the rebuilt entity lost what the editor does not know:\n%s", after)
	}
	if again, err := d.ApplyBatch(b); err != nil || !again.Replayed || again.Revision != res.Revision {
		t.Fatal("retry", again, err)
	}
	same := func(what string, d *Document, want []byte) {
		t.Helper()
		if got := snapshot(t, d); !bytes.Equal(got, want) {
			t.Fatalf("%s:\n%s\nwant\n%s", what, got, want)
		}
	}
	must(t, d.Undo())
	same("undo", d, before)
	must(t, d.Redo())
	same("redo", d, after)
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	same("recovery", d, after)
	if again, err := d.ApplyBatch(b); err != nil || !again.Replayed {
		t.Fatal("retry after recovery", again, err)
	}

	// The editor's Ctrl+Z passes over it; history.undo takes it back even
	// with a human edit on top.
	must(t, d.Edit("shelf", moveShelf(9)))
	must(t, d.UndoOwn())
	same("the editor's undo", d, after)
	must(t, d.Edit("shelf", moveShelf(9)))
	must(t, d.UndoBatch(res.Revision, "a"))
	if shelf(d) != 9 {
		t.Fatal("history.undo took the human's edit")
	}
	must(t, d.Edit("shelf back", moveShelf(0)))
	if holds(d, box) || !holds(d, gone.ID) || position(d) != 1.5 {
		t.Fatalf("history.undo:\n%s", snapshot(t, d))
	}
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	if !holds(d, gone.ID) || holds(d, box) {
		t.Fatal("saved scene")
	}
}

// A pure removal is a step too, and one that cannot apply changes nothing.
func TestStructuralBatchRefused(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	box := crate(uuid.NewV4(), 1, uuid.UUID{})
	must(t, d.Replace("box", nil, []world.SceneEntity{box}))
	before, records := snapshot(t, d), d.journal.count
	st, _ := world.StoreOf(d.World())
	rev, err := st.(core.CommandTarget).EntityRevision(box.ID)
	must(t, err)
	missing := uuid.NewV4()
	for name, b := range map[string]Batch{
		"a write to a missing entity": {Put: []world.SceneEntity{crate(box.ID, 7, uuid.UUID{})}, Commands: []core.Command{at(missing, 1)}},
		"a stale precondition":        {Remove: []uuid.UUID{box.ID}, Preconditions: []core.Precondition{{Entity: box.ID, Revision: rev + 9}}},
		"put and removed":             {Put: []world.SceneEntity{box}, Remove: []uuid.UUID{box.ID}},
		"nothing to remove":           {Remove: []uuid.UUID{missing}},
	} {
		b.AgentID = "a"
		if _, err := d.ApplyBatch(b); err == nil {
			t.Error("applied", name)
		}
		if !bytes.Equal(snapshot(t, d), before) || d.journal.count != records {
			t.Fatalf("%s left a trace:\n%s", name, snapshot(t, d))
		}
		if now, err := st.(core.CommandTarget).EntityRevision(box.ID); err != nil || now != rev {
			t.Errorf("%s moved the revision from %d to %d (%v)", name, rev, now, err)
		}
	}
	res, err := d.ApplyBatch(Batch{AgentID: "a", IdempotencyKey: "k", Remove: []uuid.UUID{box.ID}})
	must(t, err)
	if holds(d, box.ID) {
		t.Fatal("not removed")
	}
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if holds(d, box.ID) {
		t.Fatal("recovery brought it back")
	}
	must(t, d.UndoBatch(res.Revision, "a"))
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatal("history.undo of a removal")
	}
}

// TestRevertStructuralSession takes back several steps at once, also when
// they build on each other, and refuses where later work needs them.
func TestRevertStructuralSession(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	before := snapshot(t, d)
	box, lid, brief := uuid.NewV4(), uuid.NewV4(), uuid.NewV4()
	for _, b := range []Batch{
		{Put: []world.SceneEntity{crate(box, 1, uuid.UUID{}), crate(brief, 0, uuid.UUID{})}},
		{Commands: []core.Command{at(box, 2), move(4)}},
		{Put: []world.SceneEntity{crate(lid, 1, box)}, Remove: []uuid.UUID{brief}},
	} {
		b.AgentID, b.SessionID = "a", 1
		_, err := d.ApplyBatch(b)
		must(t, err)
	}
	must(t, d.Edit("on the box", core.SetField(shelfID, world.ParentComponentID, 1, core.UUIDValue(box))))
	_, err := d.RevertSession("a", 1, 0, "")
	if got := undoConflict(t, err); len(got) != 1 || got[0] != shelfID {
		t.Fatal(got)
	}
	must(t, d.UndoOwn())
	built := snapshot(t, d)
	n, err := d.RevertSession("a", 1, 0, "")
	must(t, err)
	if n != 3 || !bytes.Equal(snapshot(t, d), before) {
		t.Fatalf("reverted %d:\n%s", n, snapshot(t, d))
	}
	must(t, d.Undo())
	if !bytes.Equal(snapshot(t, d), built) {
		t.Fatalf("undo of the revert:\n%s", snapshot(t, d))
	}
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if !bytes.Equal(snapshot(t, d), built) {
		t.Fatal("recovery")
	}
}

// TestWorkspaceMergeMixed lands additions, removals, other components and
// field changes of one workspace as one step.
func TestWorkspaceMergeMixed(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	before := snapshot(t, d)
	first, err := d.Fork("ws:1")
	must(t, err)
	defer first.Discard()
	second, err := d.Fork("ws:2")
	must(t, err)
	defer second.Discard()

	shelf := worldtest.ID(20)
	st, _ := world.StoreOf(first.World())
	spawnInWorkspace(t, first, fmt.Sprintf(`{"id":"%s","components":{"world.transform":{"position":[3,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}`, shelf))
	lamp, _ := st.Lookup(lampID)
	must(t, st.Remove(lamp, gfx.SceneLightComponentID))
	body, _ := st.Lookup(bodyID)
	must(t, st.Destroy(body))
	member := instMember(t, d)
	_, err = first.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 1}, Commands: []core.Command{at(lampID, 8), at(member, 5)}})
	must(t, err)

	b := Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1}
	res, err := d.Merge(first, b)
	must(t, err)
	if !holds(d, shelf) || holds(d, bodyID) || readField(t, d.World(), core.FieldRef{Entity: member, Component: world.TransformComponentID, Field: 1}).Vec3()[0] != 5 {
		t.Fatalf("merged:\n%s", snapshot(t, d))
	}
	main, _ := world.StoreOf(d.World())
	if e, _ := main.Lookup(lampID); main.Has(e, gfx.SceneLightComponentID) {
		t.Fatal("the light the workspace removed is still there")
	}
	if again, err := d.Merge(first, b); err != nil || !again.Replayed || again.Revision != res.Revision {
		t.Fatal("retry", again, err)
	}

	// The second fork saw the lamp before it was rebuilt.
	_, err = second.World().Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent, ID: 2}, Commands: []core.Command{at(lampID, 1), at(bodyID, 1)}})
	must(t, err)
	_, err = d.Merge(second, Batch{AgentID: "b", IdempotencyKey: "m", SessionID: 2})
	want := []MergeConflict{{Entity: lampID, Reason: "changed"}, {Entity: bodyID, Reason: "deleted"}}
	if got := mergeConflicts(t, err); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatal(got)
	}

	must(t, d.UndoBatch(res.Revision, "a"))
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatalf("history.undo:\n%s\nwant\n%s", snapshot(t, d), before)
	}
	// Putting the entities back is a change as well.
	_, err = d.Merge(second, Batch{AgentID: "b", IdempotencyKey: "m2", SessionID: 2})
	if got := mergeConflicts(t, err); len(got) != 2 {
		t.Fatal(got)
	}
}

// TestWorkspaceMergeRemovalConflicts refuses a removal the edit world
// still needs, and one of a prefab's member.
func TestWorkspaceMergeRemovalConflicts(t *testing.T) {
	prefab := prefabDoc(1)
	d := labRoom(t, &prefab)
	ws, err := d.Fork("ws:1")
	must(t, err)
	defer ws.Discard()
	member := instMember(t, d)
	st, _ := world.StoreOf(ws.World())
	for _, id := range []uuid.UUID{bodyID, member} {
		e, _ := st.Lookup(id)
		must(t, st.Destroy(e))
	}
	must(t, d.Replace("on the body", nil, []world.SceneEntity{crate(worldtest.ID(30), 0, bodyID)}))
	before := snapshot(t, d)
	_, err = d.Merge(ws, Batch{AgentID: "a", IdempotencyKey: "m", SessionID: 1})
	want := []MergeConflict{{Entity: member, Reason: "prefab"}, {Entity: bodyID, Reason: "reference"}}
	if got := mergeConflicts(t, err); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatal(got, errors.Unwrap(err))
	}
	if !bytes.Equal(snapshot(t, d), before) {
		t.Fatal("a refused merge changed the document")
	}
}

// instMember returns the one member of labRoom's prefab instance.
func instMember(t *testing.T, d *Document) uuid.UUID {
	t.Helper()
	for id := range d.leaves {
		return id
	}
	t.Fatal("no member")
	return uuid.UUID{}
}
