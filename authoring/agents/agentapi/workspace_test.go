//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

const wsDoor = "605d5733-5305-8f06-ac0d-941349190ef3"

// openDoc opens a one-entity room as an edit document on the App thread.
func openDoc(t *testing.T, h *harness) *document.Document {
	t.Helper()
	root := t.TempDir()
	scene := `{"schema_version":1,"entities":[{"id":"` + wsDoor + `","components":{"world.transform":{"position":[1,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}]}`
	if err := os.WriteFile(filepath.Join(root, "room.scene"), []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	var d *document.Document
	if err := h.app.Post(func() {
		var err error
		d, err = document.Open(h.app, root, "room.scene", false)
		done <- err
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return d
}

// onApp runs fn on the App thread and waits for it.
func onApp(t *testing.T, h *harness, fn func()) {
	t.Helper()
	done := make(chan struct{})
	if err := h.app.Post(func() { fn(); close(done) }); err != nil {
		t.Fatal(err)
	}
	<-done
}

func doorX(t *testing.T, h *harness, d *document.Document) (x float32) {
	t.Helper()
	onApp(t, h, func() {
		st, _ := world.StoreOf(d.World())
		e, _ := st.Lookup(uuid.MustParse(wsDoor))
		x = st.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
	})
	return x
}

func setDoor(x float32) agent.BatchCommand {
	return agent.BatchCommand{Op: agent.OpSet, Entity: uuid.MustParse(wsDoor), Component: "world.transform", Field: "position", Value: json.RawMessage(fmt.Sprintf("[%g,0,0]", x))}
}

func TestWorkspaceForkMergeUndo(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)

	c.fail(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:none", Workspace: "ws:9"}, core.CodeNotFound)
	c.fail(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "pie"}, core.CodeInvalid)
	var fork agent.WorldResult
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:1"}, &fork)
	if fork.World.Entities != 1 || fork.World.Mode != "edit" {
		t.Fatal(fork.World)
	}
	c.fail(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:2"}, core.CodeQuota)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{setDoor(4)}}, nil)
	if doorX(t, h, d) != 1 {
		t.Fatal("a workspace batch reached the edit world")
	}
	var diff agent.WorkspaceDiffResult
	c.ok(agent.MethodWorkspaceDiff, agent.WorkspaceParams{World: "ws:1"}, &diff)
	if len(diff.Changes) != 1 || diff.Changes[0].Component != "world.transform" || diff.Changes[0].Field != "position" {
		t.Fatal(diff)
	}
	other := h.session("b", tokenB)
	other.fail(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m"}, core.CodeNotFound)

	var merged agent.MergeResult
	c.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m", Discard: true}, &merged)
	if !merged.Applied || merged.Revision == 0 || merged.Fields != 1 || doorX(t, h, d) != 4 {
		t.Fatal(merged, doorX(t, h, d))
	}

	c.fail(agent.MethodWorkspaceDiff, agent.WorkspaceParams{World: "ws:1"}, core.CodeNotFound)

	// A human edit after a second fork makes its merge a conflict list.
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:2"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:2", Commands: []agent.BatchCommand{setDoor(6)}}, nil)
	onApp(t, h, func() {
		if err := d.Edit("human", core.SetField(uuid.MustParse(wsDoor), world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 0, 0}))); err != nil {
			t.Error(err)
		}
	})
	var refused agent.MergeResult
	c.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:2", IdempotencyKey: "m2"}, &refused)
	if refused.Applied || len(refused.Conflicts) != 1 || refused.Conflicts[0].Reason != "changed" || doorX(t, h, d) != 5 {
		t.Fatal(refused)
	}
	c.ok(agent.MethodWorkspaceDiscard, agent.WorkspaceParams{World: "ws:2"}, nil)
	c.fail(agent.MethodWorkspaceDiff, agent.WorkspaceParams{World: "ws:2"}, core.CodeNotFound)

	// The merged batch can no longer be undone: the human wrote over it.
	var hist agent.HistoryResult
	c.ok(agent.MethodHistoryUndo, agent.HistoryUndoParams{World: "edit:room.scene", Revision: merged.Revision}, &hist)
	if hist.Reverted != 0 || len(hist.Conflicts) != 1 {
		t.Fatal(hist)
	}
	onApp(t, h, func() {
		if err := d.Undo(); err != nil {
			t.Error(err)
		}
	})
	c.ok(agent.MethodHistoryRevertSession, agent.RevertSessionParams{World: "edit:room.scene"}, &hist)
	if hist.Reverted != 1 || doorX(t, h, d) != 1 {
		t.Fatal(hist, doorX(t, h, d))
	}
}

// TestPlanTokenForLargeDelete: deleting more than 50 entities needs the
// plan_token of a dry run of the same batch, valid once, while nothing it
// reads changed.
func TestPlanTokenForLargeDelete(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:big"}, nil)
	spawn := []agent.BatchCommand{box(1, "root", [3]float32{}, [3]float32{1, 1, 1}, uuid.UUID{})}
	for n := 2; n <= 61; n++ {
		spawn = append(spawn, box(n, "child", [3]float32{float32(n), 0, 0}, [3]float32{1, 1, 1}, id(1)))
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:big", Commands: spawn}, nil)

	// One despawn of a root with 60 children deletes 61 entities.
	clear := agent.BatchParams{World: "edit:big", Label: "clear", Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(1)}}}
	c.fail(agent.MethodCmdBatch, clear, core.CodeInvalid)
	plan := func() string {
		t.Helper()
		dry := clear
		dry.DryRun = true
		var res agent.BatchResult
		c.ok(agent.MethodCmdBatch, dry, &res)
		if res.PlanToken == "" || res.Applied {
			t.Fatal("dry run gave no plan token", res)
		}
		return res.PlanToken
	}

	// A write to the read set since the dry run voids the token.
	stale := clear
	stale.PlanToken = plan()
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:big", Commands: []agent.BatchCommand{
		{Op: agent.OpSet, Entity: id(30), Component: "test.transform", Field: "position", Value: raw([3]float32{9, 9, 9})}}}, nil)
	c.fail(agent.MethodCmdBatch, stale, core.CodeConflict)

	// A token is for its own batch only.
	other := agent.BatchParams{World: "edit:big", Label: "other", Commands: clear.Commands, PlanToken: plan()}
	c.fail(agent.MethodCmdBatch, other, core.CodeInvalid)

	clear.PlanToken = plan()
	var res agent.BatchResult
	c.ok(agent.MethodCmdBatch, clear, &res)
	if !res.Applied || res.Despawned != 1 {
		t.Fatal(res)
	}
	c.fail(agent.MethodCmdBatch, clear, core.CodeNotFound)

	// Small deletes need no plan.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:big", Commands: spawn[:1]}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:big", Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(1)}}}, nil)
}

// TestSimOnFork: sim.* on a forked workspace runs on its step-only play
// copy, never on the authored layer the merge reads; a batch to the fork
// restarts the run from the new authored state; discarding the fork
// destroys the copy.
func TestSimOnFork(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:1"}, nil)
	worlds := func() (n int) {
		onApp(t, h, func() { n = len(h.app.Worlds()) })
		return n
	}
	base := worlds()

	var step agent.SimResult
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:1", Ticks: 3}, &step)
	if step.Tick != 3 || worlds() != base+1 {
		t.Fatal("sim.step on a fork", step, worlds(), base)
	}
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:1", Ticks: 2}, &step)
	if step.Tick != 5 {
		t.Fatal("the run did not continue", step)
	}
	var reset agent.SimResult
	c.ok(agent.MethodSimReset, agent.ResetParams{World: "ws:1"}, &reset)
	if reset.Tick != 0 {
		t.Fatal("sim.reset", reset)
	}
	other := h.session("b", tokenB)
	other.fail(agent.MethodSimStep, agent.StepParams{World: "ws:1", Ticks: 1}, core.CodeDenied)

	// A batch to the authored layer restarts the run from it.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{setDoor(4)}}, nil)
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:1", Ticks: 1}, &step)
	if step.Tick != 1 || worlds() != base+1 {
		t.Fatal("the run did not restart from the new authored state", step, worlds())
	}
	if doorX(t, h, d) != 1 {
		t.Fatal("simulation reached the edit world")
	}
	c.ok(agent.MethodWorkspaceDiscard, agent.WorkspaceParams{World: "ws:1"}, nil)
	if worlds() != base-1 {
		t.Fatal("discard left the sim copy", worlds(), base)
	}

	// world.destroy of a fork takes its copy along too.
	c.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:2"}, nil)
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:2", Ticks: 1}, nil)
	if worlds() != base+1 {
		t.Fatal("second fork", worlds(), base)
	}
	c.ok(agent.MethodWorldDestroy, agent.WorldParams{World: "ws:2"}, nil)
	if worlds() != base-1 {
		t.Fatal("world.destroy left the sim copy", worlds(), base)
	}
}

// TestBatchOnForeignWorkspace: a session cannot write to another session's
// fork, whose merge would land the edit under the owner's name and scope.
func TestBatchOnForeignWorkspace(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: allScopes()},
		{AgentID: "b", Token: tokenB, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim}}}}, store.NewPlugin())
	d := openDoc(t, h)
	a, b := h.session("a", tokenA), h.session("b", tokenB)
	a.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: "edit:room.scene", Workspace: "ws:1"}, nil)
	b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{setDoor(9)}}, core.CodeDenied)
	b.fail(agent.MethodSelectionTransform, map[string]any{"world": "ws:1", "entities": []string{wsDoor}, "translate": [3]float32{8, 0, 0}}, core.CodeDenied)
	var m agent.MergeResult
	a.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m"}, &m)
	if m.Applied || doorX(t, h, d) != 1 {
		t.Fatal(m, doorX(t, h, d))
	}
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:2"}, nil)
	b.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:2", Commands: []agent.BatchCommand{{Op: agent.OpSpawn, Entity: id(1)}}}, nil)
}

// TestPlanTokenCoversMovedChildren: a large delete needs a plan for what it
// takes when it runs, also for children that the batch itself, or somebody
// else since the dry run, put below the deleted entity.
func TestPlanTokenCoversMovedChildren(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin())
	d := openDoc(t, h)
	c := h.session("a", tokenA)
	const doc = "edit:room.scene"
	spawn := []agent.BatchCommand{{Op: agent.OpSpawn, Entity: id(1)}}
	var gather []agent.BatchCommand
	for n := 2; n <= 61; n++ {
		spawn = append(spawn, agent.BatchCommand{Op: agent.OpSpawn, Entity: id(n)})
		gather = append(gather, agent.BatchCommand{Op: agent.OpReparent, Entity: id(n), Parent: id(1)})
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: spawn}, nil)
	entities := func() int {
		var tree agent.TreeResult
		c.ok(agent.MethodWorldTree, agent.TreeParams{World: doc}, &tree)
		return tree.Total
	}
	remove := agent.BatchParams{World: doc, Commands: append(gather, agent.BatchCommand{Op: agent.OpDespawn, Entity: id(1)})}
	plan := func() string {
		t.Helper()
		dry := remove
		dry.DryRun, dry.PlanToken = true, ""
		var res agent.BatchResult
		c.ok(agent.MethodCmdBatch, dry, &res)
		if res.PlanToken == "" {
			t.Fatal("the dry run gave no token")
		}
		return res.PlanToken
	}
	c.fail(agent.MethodCmdBatch, remove, core.CodeInvalid)
	remove.PlanToken = plan()
	onApp(t, h, func() {
		if _, err := d.Reparent([]uuid.UUID{uuid.MustParse(wsDoor)}, id(1)); err != nil {
			t.Error(err)
		}
	})
	c.fail(agent.MethodCmdBatch, remove, core.CodeConflict)
	if n := entities(); n != 62 {
		t.Fatal(n, "entities left")
	}
	// Children that leave before the despawn are not deleted.
	var scatter []agent.BatchCommand
	for n := 1; n <= 61; n++ {
		scatter = append(scatter, agent.BatchCommand{Op: agent.OpReparent, Entity: id(n)})
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: gather}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: doc, Commands: append(scatter, agent.BatchCommand{Op: agent.OpDespawn, Entity: id(1)})}, nil)
	if n := entities(); n != 60 { // the door went with the group
		t.Fatal(n, "entities left")
	}
}
