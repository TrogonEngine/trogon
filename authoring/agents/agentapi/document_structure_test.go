//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func docSnapshot(t *testing.T, h *harness, d *document.Document) (s string) {
	t.Helper()
	onApp(t, h, func() {
		b, err := d.Snapshot()
		if err != nil {
			t.Error(err)
		}
		s = string(b)
	})
	return s
}

// Spawns, reparents, component changes and despawns sent straight to an
// open document are one step of its history, with the batch's field
// writes: saved, recovered, skipped by the human's Ctrl+Z and taken back
// by history.undo.
func TestStructuralBatchOnOpenDocument(t *testing.T) {
	tokens := []agentapi.Token{{AgentID: "a", Token: tokenA, Scopes: append(allScopes(), agent.ScopeFiles)}}
	h := newHarness(t, agentapi.Config{Tokens: tokens}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)
	const doc = "edit:room.scene"
	door, frame, knob := uuid.MustParse(wsDoor), uuid.NewV4(), uuid.NewV4()
	before := docSnapshot(t, h, d)
	at := func(x string) map[string]map[string]json.RawMessage {
		return map[string]map[string]json.RawMessage{"world.transform": {"position": json.RawMessage("[" + x + ",0,0]")}}
	}

	build := []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: frame, Name: "frame", Components: at("3")},
		{Op: agent.OpSpawn, Entity: knob, Parent: door, Components: at("0.5")},
		{Op: agent.OpReparent, Entity: door, Parent: frame},
		setDoor(7),
	}
	var dry, res agent.BatchResult
	for _, commands := range [][]agent.BatchCommand{
		{{Op: agent.OpSpawn, Entity: frame, Components: map[string]map[string]json.RawMessage{"world.global_transform": {}, "world.transform": {}}}},
		{{Op: agent.OpSpawn, Entity: frame}, {Op: agent.OpAdd, Entity: frame, Component: "world.global_transform"}, {Op: agent.OpAdd, Entity: frame, Component: "world.transform"}},
	} {
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: commands, DryRun: true}, &dry)
		if docSnapshot(t, h, d) != before {
			t.Fatal("transform rollback changed the document")
		}
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: build, DryRun: true}, &dry)
	if docSnapshot(t, h, d) != before {
		t.Fatal("a dry run changed the document")
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: build, Label: "door frame"}, &res)
	if res.Undo == 0 || res.Spawned != 2 || doorX(t, h, d) != 7 {
		t.Fatalf("cmd.batch: %+v, door at %v", res, doorX(t, h, d))
	}
	var diff agent.DiffResult
	c.ok(agent.MethodWorldDiff, agent.DiffParams{World: doc, Since: res.Revision - 1}, &diff)
	for _, ch := range diff.Changes {
		if ch.Batch != res.Batch {
			t.Errorf("the batch shows as several: %+v", ch)
		}
		if ch.Op == agent.OpSet && string(ch.Before) == string(ch.After) {
			t.Errorf("a write nobody asked for: %+v", ch)
		}
	}
	if len(diff.Changes) < 4 {
		t.Errorf("world.diff lists %d changes", len(diff.Changes))
	}

	built := docSnapshot(t, h, d)
	c.ok(agent.MethodDocSave, agent.DocSaveParams{World: doc}, nil)
	var path string
	onApp(t, h, func() {
		path = d.Source().Path
		if d.Dirty() {
			t.Error("dirty after doc.save")
		}
		if err := d.UndoOwn(); err == nil {
			t.Error("the human's undo found something to take back")
		}
	})
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), frame.String()) || !strings.Contains(string(b), knob.String()) {
		t.Fatalf("doc.save left the entities out (%v):\n%s", err, b)
	}

	// Taking the frame out takes the door and its knob along.
	var gone agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: frame}}}, &gone)
	onApp(t, h, func() {
		st, _ := world.StoreOf(d.World())
		if st.Len() != 0 || !d.Dirty() {
			t.Errorf("%d entities left, dirty %v", st.Len(), d.Dirty())
		}
	})
	var hist agent.HistoryResult
	c.ok(agent.MethodHistoryUndo, agent.HistoryUndoParams{World: doc, Revision: gone.Undo}, &hist)
	if got := docSnapshot(t, h, d); hist.Reverted != 1 || got != built {
		t.Fatalf("history.undo of the despawn: %+v\n%s", hist, got)
	}
	c.ok(agent.MethodHistoryUndo, agent.HistoryUndoParams{World: doc, Revision: res.Undo}, &hist)
	if got := docSnapshot(t, h, d); hist.Reverted != 1 || got != before {
		t.Fatalf("history.undo of the batch: %+v\n%s", hist, got)
	}

	// A batch that fails on its last command leaves no step behind.
	var records int
	onApp(t, h, func() { records, _, _ = d.JournalStatus() })
	bad := append(build[:2:2], agent.BatchCommand{Op: agent.OpRemove, Entity: door, Component: "world.transform"}, setDoor(1))
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: bad}, core.CodeNotFound)
	onApp(t, h, func() {
		if n, _, _ := d.JournalStatus(); n != records {
			t.Errorf("%d journal records, had %d", n, records)
		}
	})
	if got := docSnapshot(t, h, d); got != before {
		t.Fatalf("a refused batch changed the document:\n%s", got)
	}
}

// A fork that added, removed and changed entities lands as one step, and
// history.revert_session takes the session's work back.
func TestMergeStructuralFork(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)
	const doc = "edit:room.scene"
	before := docSnapshot(t, h, d)
	lamp, shade := uuid.NewV4(), uuid.NewV4()
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: []agent.BatchCommand{{Op: agent.OpSpawn, Entity: lamp, Name: "lamp"}}}, nil)
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{
		{Op: agent.OpDespawn, Entity: lamp},
		{Op: agent.OpSpawn, Entity: shade, Parent: uuid.MustParse(wsDoor), Name: "shade"},
		setDoor(4),
	}}, nil)
	var diff agent.WorkspaceDiffResult
	c.ok(agent.MethodWorkspaceDiff, agent.WorkspaceParams{World: "ws:1"}, &diff)
	if len(diff.Changes) == 0 || len(diff.Structural) != 2 {
		t.Errorf("workspace.diff: %+v", diff)
	}
	var merged agent.MergeResult
	c.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m"}, &merged)
	if !merged.Applied || len(merged.Conflicts) != 0 || doorX(t, h, d) != 4 {
		t.Fatalf("workspace.merge: %+v, door at %v", merged, doorX(t, h, d))
	}
	if s := docSnapshot(t, h, d); strings.Contains(s, lamp.String()) || !strings.Contains(s, shade.String()) {
		t.Fatalf("merged:\n%s", s)
	}
	var hist agent.HistoryResult
	c.ok(agent.MethodHistoryRevertSession, agent.RevertSessionParams{World: doc}, &hist)
	if got := docSnapshot(t, h, d); hist.Reverted != 2 || got != before {
		t.Fatalf("history.revert_session: %+v\n%s", hist, got)
	}
}

// TestParentCycle: a merge does not make a parent cycle, and a scene that
// already holds one does not hang the commands that walk its parents.
func TestParentCycle(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)
	const doc = "edit:room.scene"
	at := map[string]map[string]json.RawMessage{"world.transform": {}}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Components: at}, {Op: agent.OpSpawn, Entity: id(2), Components: at}}}, nil)
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{{Op: agent.OpReparent, Entity: id(1), Parent: id(2)}}}, nil)
	onApp(t, h, func() {
		if _, err := d.Reparent([]uuid.UUID{id(2)}, id(1)); err != nil {
			t.Error(err)
		}
	})
	var m agent.MergeResult
	c.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m"}, &m)
	if m.Applied || len(m.Conflicts) != 2 || m.Conflicts[0].Reason != "cycle" {
		t.Fatalf("%+v", m)
	}

	// As a scene edited by hand could hold it.
	onApp(t, h, func() {
		w, _ := h.app.World("ws:1")
		st, _ := world.StoreOf(w)
		e, _ := st.Lookup(id(2))
		p, err := st.Add(e, world.ParentComponentID)
		if err != nil {
			t.Error(err)
			return
		}
		p.(*world.Parent).Entity = id(1)
		st.HierarchyChanged()
	})
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(1)}}, DryRun: true}, core.CodeInvalid)
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{{Op: agent.OpReparent, Entity: uuid.MustParse(wsDoor), Parent: id(1)}}}, core.CodeInvalid)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(1)}, {Op: agent.OpDespawn, Entity: id(1)}}}, nil)
}

// TestRollbackKeepsLinks: a dry run leaves a link to a parent that the game
// destroyed, and an empty name, as they are stored.
func TestRollbackKeepsLinks(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1)}, {Op: agent.OpSpawn, Entity: id(2), Parent: id(1)}, {Op: agent.OpSpawn, Entity: id(3)}}}, nil)
	onApp(t, h, func() {
		w, _ := h.app.World("ws:1")
		st, _ := world.StoreOf(w)
		gone, _ := st.Lookup(id(1))
		child, _ := st.Lookup(id(2))
		_, err := st.Add(child, world.NameComponentID)
		if err := errors.Join(err, st.Destroy(gone)); err != nil {
			t.Error(err)
		}
	})
	state := func() (link uuid.UUID, hash string) {
		onApp(t, h, func() {
			w, _ := h.app.World("ws:1")
			st, _ := world.StoreOf(w)
			e, _ := st.Lookup(id(2))
			if p, ok := st.Get(e, world.ParentComponentID).(*world.Parent); ok {
				link = p.Entity
			}
		})
		var res agent.SimResult
		c.ok(agent.MethodSimStateHash, agent.WorldParams{World: "ws:1"}, &res)
		return link, res.StateHash
	}
	link, hash := state()
	if link != id(1) {
		t.Fatal("the store dropped the link itself", link)
	}
	for _, cmd := range []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(2), Parent: id(3)},
		{Op: agent.OpReparent, Entity: id(2)},
		{Op: agent.OpDespawn, Entity: id(2)},
	} {
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", DryRun: true, Commands: []agent.BatchCommand{cmd}}, nil)
		if l, got := state(); l != link || got != hash {
			t.Errorf("a dry %s changed the link to %s, the state from %s to %s", cmd.Op, l, hash, got)
		}
	}
}
