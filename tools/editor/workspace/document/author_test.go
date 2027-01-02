package document

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The room fixture's other entity, a child of the door.
var shelfID = uuid.MustParse("1faee284-1ae1-86cb-b362-d299c4288579")

func moveShelf(x float32) core.Command {
	return core.SetField(shelfID, world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 1e-07, 0}))
}

func shelf(d *Document) float32 {
	st, _ := world.StoreOf(d.World())
	e, _ := st.Lookup(shelfID)
	return st.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
}

func agentBatch(t *testing.T, d *Document, agent, key string, session uint32, cmds ...core.Command) uint64 {
	t.Helper()
	r, err := d.ApplyBatch(Batch{AgentID: agent, IdempotencyKey: key, SessionID: session, Label: key, Commands: cmds})
	must(t, err)
	return r.Revision
}

func undoConflict(t *testing.T, err error) []uuid.UUID {
	t.Helper()
	var uc *UndoConflictError
	if core.CodeOf(err) != core.CodeConflict || !errors.As(err, &uc) {
		t.Fatal("want an undo conflict, got", err)
	}
	return uc.Entities
}

// TestHumanUndoSkipsAgent: the editor's Ctrl+Z walks its own edits and
// never takes back an agent's batch.
func TestHumanUndoSkipsAgent(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("door", move(4)))
	agentBatch(t, d, "a", "shelf", 1, moveShelf(9))

	must(t, d.UndoOwn())
	if position(d) != 1.5 || shelf(d) != 9 {
		t.Fatal("undo touched the agent's batch", position(d), shelf(d))
	}
	if err := d.UndoOwn(); !errors.Is(err, ErrHistory) {
		t.Fatal("undid past the editor's own edits", err)
	}
	must(t, d.RedoOwn())
	if position(d) != 4 || shelf(d) != 9 {
		t.Fatal("redo", position(d), shelf(d))
	}
	if err := d.RedoOwn(); !errors.Is(err, ErrHistory) {
		t.Fatal("redid twice", err)
	}
	must(t, d.UndoOwn())
	must(t, d.RedoOwn())
	must(t, d.UndoOwn())
	if position(d) != 1.5 || shelf(d) != 9 {
		t.Fatal("second undo", position(d), shelf(d))
	}

	// The editor's newest edit is plain history navigation again.
	must(t, d.Edit("door", move(5)))
	must(t, d.UndoOwn())
	must(t, d.RedoOwn())
	if position(d) != 5 || shelf(d) != 9 {
		t.Fatal(position(d), shelf(d))
	}

	// An agent that later wrote the editor's field blocks its undo.
	agentBatch(t, d, "a", "door", 1, move(6))
	before := snapshot(t, d)
	if got := undoConflict(t, d.UndoOwn()); len(got) != 1 || got[0] != move(0).Field.Entity {
		t.Fatal(got)
	}
	if position(d) != 6 || string(snapshot(t, d)) != string(before) {
		t.Fatal("refused undo changed the world")
	}

	// The step survives recovery.
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if position(d) != 6 || shelf(d) != 9 {
		t.Fatal("recovered", position(d), shelf(d))
	}
	must(t, d.Close())
}

// TestRedoAcrossAgentBatch: undo past an agent's batch keeps what the undos
// before it left to redo.
func TestRedoAcrossAgentBatch(t *testing.T) {
	for _, checked := range []bool{false, true} {
		a, root, orig := fixture(t)
		must(t, os.WriteFile(filepath.Join(root, "other.scene"), orig, 0600))
		d := openRoom(t, a, root, false)
		o, err := Open(a, root, "other.scene", false)
		must(t, err)
		step := func(redo bool, want, other float32) {
			t.Helper()
			switch {
			case checked:
				err = UndoOwnChecked([]*Document{d, o}, redo, nil)
			case redo:
				err = d.RedoOwn()
			default:
				err = d.UndoOwn()
			}
			must(t, err)
			if position(d) != want || checked && position(o) != other || shelf(d) != 9 {
				t.Fatal("redo", redo, "door", position(d), "want", want, "other", position(o), "want", other)
			}
		}
		must(t, d.Edit("one", move(4)))
		agentBatch(t, d, "a", "shelf", 1, moveShelf(9))
		must(t, d.Edit("two", move(5)))
		if checked {
			must(t, o.Edit("other", move(7)))
		}
		must(t, d.Edit("three", move(6)))
		for range 2 {
			step(false, 5, 7)
			if checked {
				step(false, 5, 1.5)
			}
			step(false, 4, 1.5)
			step(false, 1.5, 1.5)
			step(true, 4, 1.5)
			step(true, 5, 1.5)
			if checked {
				step(true, 5, 7)
			}
			step(true, 6, 7)
		}
		if checked {
			err = UndoOwnChecked([]*Document{d, o}, true, nil)
		} else {
			err = d.RedoOwn()
		}
		if !errors.Is(err, ErrHistory) {
			t.Fatal("redid too much", err)
		}
	}
}

// TestHistoryUndoBatch: history.undo takes back one agent batch by its
// revision, only while every field it wrote still holds what it left.
func TestHistoryUndoBatch(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	r1 := agentBatch(t, d, "a", "shelf", 1, moveShelf(9))
	r2 := agentBatch(t, d, "b", "door", 2, move(6))
	must(t, d.Edit("door", move(7)))

	var author core.Author
	d.World().Commands().OnResult(func(r *core.BatchResult) { author = r.Author })
	must(t, d.UndoBatch(r1, "a"))
	if shelf(d) != 0.1 || position(d) != 7 || author.Kind != core.AuthorAgent {
		t.Fatal(shelf(d), position(d), author)
	}
	if err := d.UndoBatch(r1, "a"); core.CodeOf(err) != core.CodeNotFound {
		t.Fatal("undid a batch twice", err)
	}
	if got := undoConflict(t, d.UndoBatch(r2, "b")); len(got) != 1 || got[0] != move(0).Field.Entity {
		t.Fatal(got)
	}
	if position(d) != 7 {
		t.Fatal("refused undo moved the door")
	}
	must(t, d.UndoOwn())
	must(t, d.UndoBatch(r2, ""))
	if position(d) != 1.5 || shelf(d) != 0.1 {
		t.Fatal(position(d), shelf(d))
	}
	// Each revert is one plain history step.
	must(t, d.Undo())
	if position(d) != 6 {
		t.Fatal("undo of a revert", position(d))
	}
}

// TestHistoryRevertSession rolls back one agent session as one step and
// leaves other agents' work in place.
func TestHistoryRevertSession(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	agentBatch(t, d, "a", "k1", 1, move(4))
	agentBatch(t, d, "b", "k1", 1, moveShelf(9))
	agentBatch(t, d, "a", "k2", 1, move(5), moveShelf(9))
	agentBatch(t, d, "a", "k3", 2, moveShelf(9))

	n, err := d.RevertSession("a", 1, 0, "")
	must(t, err)
	if n != 2 || position(d) != 1.5 || shelf(d) != 9 {
		t.Fatal(n, position(d), shelf(d))
	}
	if n, err := d.RevertSession("a", 1, 0, ""); n != 0 || err != nil {
		t.Fatal("reverted a session twice", n, err)
	}
	must(t, d.Undo())
	if position(d) != 5 {
		t.Fatal("revert was not one step", position(d))
	}
	must(t, d.Redo())
	since := agentBatch(t, d, "a", "k4", 1, move(8))
	agentBatch(t, d, "a", "k5", 1, move(3))
	n, err = d.RevertSession("a", 0, since, "")
	must(t, err)
	if n != 2 || position(d) != 1.5 {
		t.Fatal("since", n, position(d))
	}
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if position(d) != 1.5 || shelf(d) != 9 {
		t.Fatal("recovered", position(d), shelf(d))
	}
	must(t, d.Close())
}

// TestUndoOwnCheckedAcrossDocuments: the editor's Ctrl+Z over several open
// documents skips an agent batch in another document, and stays plain
// history navigation while the editor's edit is newest.
func TestUndoOwnCheckedAcrossDocuments(t *testing.T) {
	a, root, orig := fixture(t)
	must(t, os.WriteFile(filepath.Join(root, "other.scene"), orig, 0600))
	d := openRoom(t, a, root, false)
	o, err := Open(a, root, "other.scene", false)
	must(t, err)
	docs := []*Document{d, o}

	must(t, d.Edit("door", move(4)))
	agentBatch(t, o, "a", "shelf", 1, moveShelf(9))
	must(t, UndoOwnChecked(docs, false, nil))
	if position(d) != 1.5 || shelf(o) != 9 {
		t.Fatal("undo", position(d), shelf(o))
	}
	if err := UndoOwnChecked(docs, false, nil); !errors.Is(err, ErrHistory) {
		t.Fatal("undid an agent batch", err)
	}
	must(t, UndoOwnChecked(docs, true, nil))
	if position(d) != 4 || shelf(o) != 9 {
		t.Fatal("redo", position(d), shelf(o))
	}

	// The editor's newest edit is plain navigation, redo included.
	must(t, o.Edit("other door", move(2)))
	must(t, UndoOwnChecked(docs, false, nil))
	if position(o) != 1.5 || shelf(o) != 9 || o.history.cursor != o.history.count-1 {
		t.Fatal("plain undo", position(o), shelf(o))
	}
	must(t, UndoOwnChecked(docs, true, nil))
	if position(o) != 2 {
		t.Fatal("plain redo", position(o))
	}
}

// TestApprovedBatchIsOwn: a batch the human approved in the editor, such as
// an accepted Lab proposal, is the human's own Ctrl+Z step.
func TestApprovedBatchIsOwn(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	agentBatch(t, d, "a", "shelf", 1, moveShelf(9))
	batch := Batch{AgentID: "editor.proposal", IdempotencyKey: "p", Label: "proposal", Approved: true, Commands: []core.Command{move(4)}}
	_, err := d.ApplyBatch(batch)
	must(t, err)
	batch.Approved = false
	if _, err := d.ApplyBatch(batch); err == nil {
		t.Fatal("reused key with different approval")
	}
	must(t, d.UndoOwn())
	if position(d) != 1.5 || shelf(d) != 9 {
		t.Fatal(position(d), shelf(d))
	}
	if err := d.UndoOwn(); !errors.Is(err, ErrHistory) {
		t.Fatal("undid the unapproved agent batch", err)
	}
}

// TestHistoryUndoSpawnBatch: history.undo of an agent's spawn batch
// removes its entities, refuses while the human edited one of them or
// refers to it, and survives a reopen.
func TestHistoryUndoSpawnBatch(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	st, _ := world.StoreOf(d.World())
	sc, err := world.ParseScene([]byte(`{"schema_version":1,"entities":[{"id":"00000000-0000-7000-8000-000000000031","components":{"world.transform":{"position":[5,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}]}`), st.Types(), nil)
	must(t, err)
	id := sc.Entities[0].ID
	if _, err := d.ApplyBatch(Batch{AgentID: "a", IdempotencyKey: "bad", SessionID: 1, Label: "crate",
		Put: []world.SceneEntity{sc.Entities[0], sc.Entities[0]}}); core.CodeOf(err) != core.CodeInvalid {
		t.Fatal("put one entity twice", err)
	}
	res, err := d.ApplyBatch(Batch{AgentID: "a", IdempotencyKey: "crate", SessionID: 1, Label: "crate",
		Put: sc.Entities})
	must(t, err)
	if len(res.Minted) != 1 || res.Minted[0] != id {
		t.Fatal("spawn kept its ID", res.Minted)
	}
	moveCrate := core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{6, 0, 0}))
	must(t, d.Edit("crate", moveCrate))
	if got := undoConflict(t, d.UndoBatch(res.Revision, "a")); len(got) != 1 || got[0] != id {
		t.Fatal(got)
	}
	must(t, d.UndoOwn())
	parent := core.SetField(shelfID, world.ParentComponentID, 1, core.UUIDValue(id))
	must(t, d.Edit("shelf on crate", parent))
	if got := undoConflict(t, d.UndoBatch(res.Revision, "a")); len(got) != 1 || got[0] != shelfID {
		t.Fatal("removed an entity the shelf hangs from", got)
	}
	must(t, d.UndoOwn())
	must(t, d.UndoBatch(res.Revision, "a"))
	if _, ok := st.Lookup(id); ok {
		t.Fatal("history.undo left the crate")
	}
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	st, _ = world.StoreOf(d.World())
	if _, ok := st.Lookup(id); ok || position(d) != 1.5 {
		t.Fatal("recovered", ok, position(d))
	}
	must(t, d.Undo())
	if _, ok := st.Lookup(id); !ok {
		t.Fatal("undo of the recovered revert")
	}
	must(t, d.Close())
}

// TestRevertParentCycle: an agent takes the shelf off the door and the person
// hangs the door from the shelf. Giving the shelf its old parent back would
// make each the other's parent.
func TestRevertParentCycle(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	door := move(0).Field.Entity
	r := agentBatch(t, d, "a", "off", 1, core.SetField(shelfID, world.ParentComponentID, 1, core.UUIDValue(uuid.UUID{})))
	_, err := d.Reparent([]uuid.UUID{door}, shelfID)
	must(t, err)
	before := snapshot(t, d)
	_, session := d.RevertSession("a", 1, 0, "a")
	for _, err := range []error{d.UndoBatch(r, "a"), session} {
		if got := undoConflict(t, err); len(got) != 2 || !slices.Contains(got, door) || !slices.Contains(got, shelfID) {
			t.Fatal(got)
		}
	}
	if string(snapshot(t, d)) != string(before) {
		t.Fatal("a refused undo changed the scene")
	}
	must(t, d.UndoOwn())
	must(t, d.UndoBatch(r, "a"))
	must(t, d.Close())
}
