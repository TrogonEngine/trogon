//go:build agentapi

package agentapi_test

// doc.save (blueprint §10; M5.10).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestDocSave: an agent saves its edit, the file reopens to the same
// bytes, and saves are refused without the scopes, with a stale hash,
// over unsaved human edits and while Play runs.
func TestDocSave(t *testing.T) {
	tokens := []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: append(allScopes(), agent.ScopeFiles)},
		{AgentID: "b", Token: tokenB, Scopes: allScopes()}, // no files
		{AgentID: "other", Token: tokenR, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles, agent.EditScope("other.scene")}},
	}
	h := newHarness(t, agentapi.Config{Tokens: tokens}, store.NewPlugin())
	d := openDoc(t, h)
	var path string
	onApp(t, h, func() { path = d.Source().Path })
	a := h.session("a", tokenA)
	const doc = "edit:room.scene"

	// The agent's change lands through a workspace merge, as one
	// attributed step of the document's history.
	a.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: doc, Workspace: "ws:1"}, nil)
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{setDoor(3)}}, nil)
	a.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m", Discard: true}, nil)
	h.session("b", tokenB).fail(agent.MethodDocSave, agent.DocSaveParams{World: doc}, core.CodeDenied)
	h.session("other", tokenR).fail(agent.MethodDocSave, agent.DocSaveParams{World: doc}, core.CodeDenied)
	before, _ := os.ReadFile(path)
	stale := sha256.Sum256(append(before, ' '))
	a.fail(agent.MethodDocSave, agent.DocSaveParams{World: doc, Hash: hex.EncodeToString(stale[:])}, core.CodeConflict)

	cur := sha256.Sum256(before)
	var saved agent.DocSaveResult
	a.ok(agent.MethodDocSave, agent.DocSaveParams{World: doc, Hash: hex.EncodeToString(cur[:])}, &saved)
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(disk)
	if saved.Hash != hex.EncodeToString(sum[:]) || saved.Bytes != len(disk) || bytes.Equal(disk, before) {
		t.Fatalf("doc.save: %+v; %d bytes on disk", saved, len(disk))
	}
	// Reopened, the file reads back as the saved document, byte for byte.
	var snap []byte
	onApp(t, h, func() {
		if d.Dirty() {
			t.Error("the document is still dirty after doc.save")
		}
		snap, err = d.Snapshot()
	})
	if err != nil || !bytes.Equal(snap, disk) {
		t.Fatalf("the saved document differs from the file (%v)\nfile %s\ndoc  %s", err, disk, snap)
	}
	// Reopened in a fresh App, the file reads back to the same bytes.
	fresh := core.NewApp(store.NewPlugin())
	if err := fresh.Start(); err != nil {
		t.Fatal(err)
	}
	reopened, err := document.Open(fresh, filepath.Dir(path), filepath.Base(path), false)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := reopened.Snapshot(); err != nil || !bytes.Equal(again, disk) {
		t.Fatalf("reopened: %v\nfile %s\nreopened %s", err, disk, again)
	}
	if err := fresh.Shutdown(); err != nil {
		t.Error(err)
	}
	if doorX(t, h, d) != 3 {
		t.Error("the door moved")
	}
	// Saving again with the new hash writes the same bytes.
	var again agent.DocSaveResult
	a.ok(agent.MethodDocSave, agent.DocSaveParams{World: doc, Hash: saved.Hash}, &again)
	if again.Hash != saved.Hash {
		t.Errorf("a clean save changed the file: %s, %s", saved.Hash, again.Hash)
	}

	// A human edit not yet saved: busy, reason human_unsaved.
	onApp(t, h, func() {
		if err := d.Edit("human", core.SetField(uuid.MustParse(wsDoor), world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 0, 0}))); err != nil {
			t.Error(err)
		}
	})
	e := a.fail(agent.MethodDocSave, agent.DocSaveParams{World: doc, Hash: saved.Hash}, core.CodeBusy)
	if !slices.Contains(e.Data.Details, "human_unsaved") {
		t.Errorf("busy without human_unsaved: %+v", e.Data)
	}
	onApp(t, h, func() {
		if err := d.Save(); err != nil {
			t.Error(err)
		}
	})

	// Play: a play world is not a document, and nothing saves while Play
	// runs.
	a.fail(agent.MethodDocSave, agent.DocSaveParams{World: "pie"}, core.CodeInvalid)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	e = a.fail(agent.MethodDocSave, agent.DocSaveParams{World: doc}, core.CodeBusy)
	if !slices.Contains(e.Data.Details, "playing") {
		t.Errorf("busy without playing: %+v", e.Data)
	}
	a.ok(agent.MethodWorldDestroy, agent.WorldParams{World: "pie"}, nil)
	a.ok(agent.MethodDocSave, agent.DocSaveParams{World: doc}, nil)

	// Read-only mode denies it like any write.
	h.p.SetReadOnly(true)
	a.fail(agent.MethodDocSave, agent.DocSaveParams{World: doc}, core.CodeDenied)
}
