//go:build agentapi

package agentapi_test

import (
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Field writes sent straight to an open document are steps of its
// history: unsaved until saved, taken back by history.undo, and left alone
// by the human's Ctrl+Z.
func TestBatchOnOpenDocument(t *testing.T) {
	tokens := []agentapi.Token{{AgentID: "a", Token: tokenA, Scopes: append(allScopes(), agent.ScopeFiles)}}
	h := newHarness(t, agentapi.Config{Tokens: tokens}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)
	const doc = "edit:room.scene"

	var set agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: []agent.BatchCommand{setDoor(1.25)}}, &set)
	if set.Undo == 0 {
		t.Errorf("cmd.batch: %+v", set)
	}
	c.ok(agent.MethodDocSave, agent.DocSaveParams{World: doc}, nil)
	var path string
	onApp(t, h, func() { path = d.Source().Path })
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(strings.Join(strings.Fields(string(b)), ""), "[1.25,0,0]") {
		t.Errorf("doc.save left the batch out (%v):\n%s", err, b)
	}

	var moved agent.SelectionTransformResult
	c.ok(agent.MethodSelectionTransform, agent.SelectionTransformParams{World: doc, Entities: []uuid.UUID{uuid.MustParse(wsDoor)},
		Translate: [3]float32{2, 0, 0}, IdempotencyKey: "k"}, &moved)
	if moved.Undo <= set.Undo || doorX(t, h, d) != 3.25 {
		t.Fatalf("transform: %+v, door at %v", moved, doorX(t, h, d))
	}
	onApp(t, h, func() {
		if !d.Dirty() {
			t.Error("the document does not know it changed")
		}
		if err := d.UndoOwn(); err == nil {
			t.Error("the human's undo found something to take back")
		}
	})
	if x := doorX(t, h, d); x != 3.25 {
		t.Errorf("the human's undo moved the agent's door to %v", x)
	}
	var hist agent.HistoryResult
	c.ok(agent.MethodHistoryUndo, agent.HistoryUndoParams{World: doc, Revision: moved.Undo}, &hist)
	if hist.Reverted != 1 || doorX(t, h, d) != 1.25 {
		t.Fatalf("history.undo: %+v, door at %v", hist, doorX(t, h, d))
	}
}

// Once a batch is taken back and the document saved, the file has the bytes
// it had, and a reload has nothing to lose.
func TestReloadAfterUndo(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens()}, store.NewPlugin())
	d := openDoc(t, h)
	path := ""
	onApp(t, h, func() { path = d.Source().Path })
	c := h.session("a", tokenA)
	move := func(x float32) (set agent.BatchResult) {
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: roomDoc, Commands: []agent.BatchCommand{setDoor(x)}}, &set)
		return set
	}
	save := func() {
		onApp(t, h, func() {
			if err := d.Save(); err != nil {
				t.Error(err)
			}
		})
	}
	move(1.25)
	save()
	c.ok(agent.MethodHistoryUndo, agent.HistoryUndoParams{World: roomDoc, Revision: move(5).Undo}, nil)
	save()
	moveDoorOnDisk(t, path, "1.25", "7")
	c.ok(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}, nil)
	if x := doorX(t, h, d); x != 7 {
		t.Errorf("the door is at %v, want where the file has it", x)
	}
}
