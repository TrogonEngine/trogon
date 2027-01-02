//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// id returns a fixed UUID for test entity n, so runs are reproducible.
func id(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("00000000-0000-7000-8000-%012x", n))
}

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

// box returns a spawn command for a box at pos with size.
func box(n int, name string, pos, size [3]float32, parent uuid.UUID) agent.BatchCommand {
	return agent.BatchCommand{Op: agent.OpSpawn, Entity: id(n), Parent: parent, Name: name,
		Components: map[string]map[string]json.RawMessage{
			"test.transform": {"position": raw(pos), "scale": raw(size)},
			"test.shape":     {"color": raw([4]float32{0.8, 0.7, 0.6, 1})},
		}}
}

// room is the first reference-game room as a batch: a floor, four walls
// under it in the hierarchy, and a lamp.
func room() []agent.BatchCommand {
	return []agent.BatchCommand{
		box(1, "floor", [3]float32{0, -0.05, 0}, [3]float32{8, 0.1, 6}, uuid.UUID{}),
		box(2, "wall north", [3]float32{0, 1.5, -3}, [3]float32{8, 3, 0.2}, id(1)),
		box(3, "wall south", [3]float32{0, 1.5, 3}, [3]float32{8, 3, 0.2}, id(1)),
		box(4, "wall east", [3]float32{4, 1.5, 0}, [3]float32{0.2, 3, 6}, id(1)),
		box(5, "wall west", [3]float32{-4, 1.5, 0}, [3]float32{0.2, 3, 6}, id(1)),
		box(6, "lamp", [3]float32{0, 2.5, 0}, [3]float32{0.3, 0.3, 0.3}, id(1)),
	}
}

func TestGuideSessionsAndErrors(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.connect()

	var guide agent.GuideResult
	c.ok(agent.MethodHelpGuide, struct{}{}, &guide)
	if guide.APIVersion != agent.APIVersion || !strings.Contains(guide.Text, "Y up") || len(guide.Methods) != len(agent.Methods()) {
		t.Errorf("guide: version %q, %d methods, text %.40q", guide.APIVersion, len(guide.Methods), guide.Text)
	}
	if guide.ServerEpoch == "" || len(guide.SchemaEpoch) != 16 {
		t.Errorf("guide meta = %+v", guide.Meta)
	}

	c.fail(agent.MethodWorldList, struct{}{}, core.CodeDenied)
	c.fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenB}, core.CodeDenied)
	c.fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA, APIVersion: "1.0.0"}, core.CodeInvalid)

	var open agent.OpenResult
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, &open)
	if open.Session == 0 || open.Limits.MaxBatchCommands == 0 || open.ServerEpoch != guide.ServerEpoch {
		t.Errorf("open = %+v", open)
	}
	c.fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, core.CodeInvalid)

	resp := c.call("world.teleport", struct{}{})
	if resp.Error == nil || resp.Error.Code != agent.CodeMethodNotFound || resp.Error.Data.Code != core.CodeInvalid {
		t.Errorf("unknown method: %+v", resp.Error)
	}
	resp = c.raw([]byte("{not json\n"))
	if resp.Error == nil || resp.Error.Code != agent.CodeParseError {
		t.Errorf("malformed JSON: %+v", resp.Error)
	}
	c.fail(agent.MethodWorldTree, map[string]any{"world": "edit:x", "bogus": 1}, core.CodeInvalid)
	c.fail(agent.MethodWorldTree, agent.TreeParams{World: "edit:nope"}, core.CodeNotFound)
	c.fail(agent.MethodWorldTree, agent.TreeParams{World: "the world"}, core.CodeInvalid)

	// Every error carries the metadata too.
	e := c.fail(agent.MethodWorldRevision, agent.WorldParams{World: "ws:none"}, core.CodeNotFound)
	if e.Data.ServerEpoch != guide.ServerEpoch {
		t.Errorf("error meta = %+v", e.Data.Meta)
	}

	var list agent.SessionListResult
	c.ok(agent.MethodSessionList, struct{}{}, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].AgentID.Text != "a" || list.Sessions[0].AgentID.Source != "agent_id" {
		t.Errorf("sessions = %+v", list.Sessions)
	}
}

func TestScopesAndReadOnly(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: allScopes()},
		{AgentID: "doc", Token: tokenB, Scopes: []agent.Scope{agent.ScopeRead, agent.EditScope("room1")}},
		{AgentID: "reader", Token: tokenR, Scopes: []agent.Scope{agent.ScopeRead}},
	}})
	r := h.session("reader", tokenR)
	r.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, core.CodeDenied)
	r.fail(agent.MethodSimStateHash, agent.WorldParams{World: "ws:a"}, core.CodeDenied)
	r.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1"}, core.CodeDenied)

	d := h.session("doc", tokenB)
	d.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	d.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room2"}, core.CodeDenied)
	d.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:mine"}, core.CodeDenied)
	d.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()[:1]}, nil)
	// sim.* never runs on an edit world, whatever the scopes.
	a := h.session("a", tokenA)
	a.fail(agent.MethodSimStep, agent.StepParams{World: "edit:room1", Ticks: 1}, core.CodeInvalid)
	a.fail(agent.MethodSimInjectInput, agent.InjectParams{World: "edit:room1"}, core.CodeInvalid)

	h.p.SetReadOnly(true)
	d.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()[1:2]}, core.CodeDenied)
	d.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1"}, nil)
	h.p.SetReadOnly(false)
	d.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()[1:2]}, nil)
}

func TestBatchBuildsRoom(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)

	var br agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Label: "build room", Commands: room(), IdempotencyKey: "room-1"}, &br)
	if !br.Applied || br.Batch != 1 || br.Spawned != 6 || br.Fields != 18 || br.Revision != 1 {
		t.Fatalf("batch = %+v", br)
	}

	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1", Components: []string{"test.transform"}}, &tree)
	if tree.Total != 6 || len(tree.Entities) != 6 || tree.Truncated {
		t.Fatalf("tree: total %d, %d entities", tree.Total, len(tree.Entities))
	}
	wall := tree.Entities[1]
	if wall.ID != id(2) || wall.Parent != id(1) || wall.Name.Text != "wall north" || wall.Name.Source != "entity.name" ||
		wall.Revision != 1 || !slices.Equal(wall.Components, []string{"test.transform", "test.shape"}) {
		t.Errorf("wall = %+v", wall)
	}
	if got := string(wall.Values["test.transform"]["position"]); got != "[0,1.5,-3]" {
		t.Errorf("wall position = %s", got)
	}
	if got := string(wall.Values["test.transform"]["rotation"]); got != "[0,0,0,1]" {
		t.Errorf("default rotation = %s, want the identity", got)
	}

	// A retry with the same key returns the first result and changes
	// nothing; the same key with another batch is invalid.
	var again agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Label: "build room", Commands: room(), IdempotencyKey: "room-1"}, &again)
	if !again.Replayed || again.Batch != 1 {
		t.Errorf("replay = %+v", again)
	}
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()[:2], IdempotencyKey: "room-1"}, core.CodeInvalid)
	// Without a key, the client-supplied UUIDs make a blind retry a
	// conflict instead of a duplicate room.
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()}, core.CodeConflict)

	var rev agent.WorldResult
	c.ok(agent.MethodWorldRevision, agent.WorldParams{World: "edit:room1"}, &rev)
	if rev.World.Revision != 1 || rev.World.Entities != 6 || rev.World.Mode != "edit" {
		t.Errorf("revision = %+v", rev.World)
	}
}

func TestBatchAtomicity(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()}, nil)
	revision := func() uint64 {
		var r agent.WorldResult
		c.ok(agent.MethodWorldRevision, agent.WorldParams{World: "edit:room1"}, &r)
		return r.World.Revision
	}

	// Every schema problem is reported at once, and nothing changes.
	e := c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{
		box(10, "ok", [3]float32{}, [3]float32{1, 1, 1}, uuid.UUID{}),
		{Op: agent.OpSet, Entity: id(2), Component: "test.shape", Field: "color", Value: raw([4]float32{2, 0, 0, 1})},
		{Op: agent.OpSet, Entity: id(2), Component: "test.nope", Field: "x", Value: raw(1)},
		{Op: agent.OpSet, Entity: id(2), Component: "test.transform", Field: "position", Value: raw([2]float32{1, 2})},
		{Op: agent.OpAdd, Entity: id(2), Component: "test.health", Values: map[string]json.RawMessage{"hp": raw(50)}},
		{Op: "teleport", Entity: id(2)},
	}}, core.CodeInvalid)
	if len(e.Data.Details) != 5 {
		t.Errorf("details = %q, want 5 problems (range, component, arity, runtime field in an edit world, op)", e.Data.Details)
	}

	// A batch that fails while applying leaves the world as it was: the
	// spawn before the failing command is undone.
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{
		box(11, "rolled back", [3]float32{}, [3]float32{1, 1, 1}, uuid.UUID{}),
		{Op: agent.OpDespawn, Entity: id(99)},
	}}, core.CodeNotFound)
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{
		{Op: agent.OpDespawn, Entity: id(1)}, // the floor and its walls
		{Op: agent.OpSet, Entity: id(3), Component: "test.transform", Field: "position", Value: raw([3]float32{1, 1, 1})},
	}}, core.CodeNotFound)
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(1), Parent: id(2)},
	}}, core.CodeInvalid)
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1", Components: []string{"test.transform"}}, &tree)
	if tree.Total != 6 || revision() != 1 || tree.Entities[2].Parent != id(1) {
		t.Fatalf("after failed batches: %d entities at revision %d", tree.Total, revision())
	}

	// A stale precondition is a conflict.
	move := agent.BatchCommand{Op: agent.OpSet, Entity: id(6), Component: "test.transform", Field: "position", Value: raw([3]float32{1, 2.5, 0})}
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{move},
		Preconditions: []agent.Precondition{{Entity: id(6), Rev: 7}}}, core.CodeConflict)

	// A dry run returns the diff and changes nothing.
	var dry agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", DryRun: true, Commands: []agent.BatchCommand{move},
		Preconditions: []agent.Precondition{{Entity: id(6), Rev: 1}}}, &dry)
	if dry.Applied || !dry.DryRun || len(dry.Diff) != 1 || string(dry.Diff[0].Before) != "[0,2.5,0]" || string(dry.Diff[0].After) != "[1,2.5,0]" {
		t.Errorf("dry run = %+v", dry)
	}
	if revision() != 1 {
		t.Error("the dry run changed the revision")
	}

	// Applied for real, the entity's revision moves with the world's.
	var br agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{move},
		Preconditions: []agent.Precondition{{Entity: id(6), Rev: 1}}}, &br)
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1", IDs: []uuid.UUID{id(6), id(5)}}, &tree)
	if br.Revision != 2 || tree.Entities[0].Revision != 1 || tree.Entities[1].Revision != 2 {
		t.Errorf("revisions: batch %d, wall %d, lamp %d", br.Revision, tree.Entities[0].Revision, tree.Entities[1].Revision)
	}

	// Despawning removes the whole subtree; the diff shows who did what.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Label: "clear", Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(1)}}}, nil)
	var diff agent.DiffResult
	c.ok(agent.MethodWorldDiff, agent.DiffParams{World: "edit:room1", Since: 1}, &diff)
	if len(diff.Changes) != 2 || diff.Changes[0].Op != agent.OpSet || diff.Changes[0].Author != "agent:1" ||
		diff.Changes[1].Op != agent.OpDespawn || diff.Changes[1].Revision != 3 || diff.Changes[1].Label.Text != "clear" {
		t.Errorf("diff = %+v", diff.Changes)
	}
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1"}, &tree)
	if tree.Total != 0 {
		t.Errorf("%d entities left after despawning the root", tree.Total)
	}
	c.fail(agent.MethodWorldDiff, agent.DiffParams{World: "edit:room1", Since: 9}, core.CodeInvalid)
}

func TestTreePagination(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, nil)
	var cmds []agent.BatchCommand
	for i := range 10 {
		cmds = append(cmds, box(20+i, "crate", [3]float32{float32(i), 0, 0}, [3]float32{1, 1, 1}, uuid.UUID{}))
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:a", Commands: cmds}, nil)

	var seen []uuid.UUID
	cursor := ""
	for range 5 {
		var page agent.TreeResult
		c.ok(agent.MethodWorldTree, agent.TreeParams{World: "ws:a", Limit: 3, Cursor: cursor}, &page)
		for _, e := range page.Entities {
			seen = append(seen, e.ID)
		}
		if !page.Truncated {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != 10 || !slices.IsSortedFunc(seen, uuid.UUID.Compare) {
		t.Fatalf("paged %d entities: %v", len(seen), seen)
	}
	var page agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "ws:a", Limit: 3}, &page)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:a", Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(25)}}}, nil)
	c.fail(agent.MethodWorldTree, agent.TreeParams{World: "ws:a", Limit: 3, Cursor: page.NextCursor}, core.CodeConflict)
}

func TestLeaseOneWriterPerScene(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	a := h.session("a", tokenA)
	b := h.session("b", tokenB)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	e := b.fail(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()[:1]}, core.CodeBusy)
	if e.Data.RetryAfterMS <= 0 {
		t.Errorf("busy without retry_after_ms: %+v", e.Data)
	}
	// Another scene is free; reading is never blocked.
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room2"}, nil)
	b.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:room1"}, nil)
	// The lease ends with the session.
	a.ok(agent.MethodSessionClose, struct{}{}, nil)
	b.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()[:1]}, nil)
}

func TestWorkspaceOwnershipAndSweep(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxPlayWorlds: 2}})
	a := h.session("a", tokenA)
	b := h.session("b", tokenB)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a", Seed: 7}, nil)
	a.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a2"}, core.CodeQuota) // one workspace per session
	b.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, core.CodeConflict)
	b.fail(agent.MethodSimStep, agent.StepParams{World: "ws:a", Ticks: 1}, core.CodeDenied)
	b.fail(agent.MethodWorldDestroy, agent.WorldParams{World: "ws:a"}, core.CodeDenied)
	b.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:b"}, nil)
	c := h.session("a", tokenA)
	c.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, core.CodeQuota) // MaxPlayWorlds

	// Closing the session sweeps its workspace. (A lost connection
	// keeps it for the resume grace period: control_test.go.)
	a.ok(agent.MethodSessionClose, struct{}{}, nil)
	for range 1000 {
		var list agent.WorldListResult
		c.ok(agent.MethodWorldList, struct{}{}, &list)
		if !slices.ContainsFunc(list.Worlds, func(w agent.WorldInfo) bool { return w.World == "ws:a" }) {
			b.ok(agent.MethodWorldDestroy, agent.WorldParams{World: "ws:b"}, nil)
			return
		}
	}
	t.Fatal("the closed session's workspace was not destroyed")
}

// storePlugin pretends to be the world plugin.
type storePlugin struct{ core.BasePlugin }

func (storePlugin) ID() string                  { return "test.store" }
func (storePlugin) Provides() []core.Capability { return []core.Capability{"world.store"} }

// TestWorldStoreWithoutStore: with a "world.store" provider present the
// plugin uses that store's adapter, never the stand-in, so a provider that
// gives worlds no store is an error when a world is made.
func TestWorldStoreWithoutStore(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, storePlugin{})
	c := h.session("a", tokenA)
	e := c.fail(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, core.CodeInternal)
	if !strings.Contains(e.Message, "no world.Store resource") {
		t.Errorf("error %q", e.Message)
	}
}

func TestSessionDiscovery(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: []agentapi.Token{
		{AgentID: "reader", Token: tokenR, Scopes: []agent.Scope{agent.ScopeRead}},
		{AgentID: "a", Token: tokenA, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim}},
		{AgentID: "b", Token: tokenB, Scopes: []agent.Scope{agent.EditScope("room7"), agent.ScopeFiles}},
	}})
	for _, test := range []struct {
		id, token   string
		allow, deny []string
	}{
		{"reader", tokenR, []string{"entity.find", "selection.set", "sim.farm"}, []string{"cmd.batch", "sim.step", "viewport.capture", "world.create"}},
		{"a", tokenA, []string{"world.create", "sim.step", "cmd.batch", "workspace.discard"}, []string{"history.undo", "workspace.merge", "workspace.fork", "scene.reload", "assets.list"}},
		{"b", tokenB, []string{"doc.save", "scene.reload", "workspace.fork", "history.undo"}, []string{"sim.step", "workspace.merge", "workspace.discard", "entity.find"}},
	} {
		c, open := openFull(h, test.id, test.token)
		var guide agent.GuideResult
		c.ok(agent.MethodHelpGuide, struct{}{}, &guide)
		if !slices.Equal(guide.Methods, open.Methods) || !strings.Contains(guide.Text, "read_only=false") || strings.Contains(guide.Text, open.Resume) || strings.Contains(guide.Text, test.token) {
			t.Errorf("guide does not describe session %s safely", test.id)
		}
		has := func(name string) bool {
			return slices.ContainsFunc(guide.Methods, func(m agent.MethodLine) bool { return m.Name == name })
		}
		for _, name := range test.allow {
			if !has(name) {
				t.Errorf("%s missing %s", test.id, name)
			}
		}
		for _, name := range test.deny {
			if has(name) {
				t.Errorf("%s offered %s", test.id, name)
			}
		}
		h.p.SetReadOnly(true)
		c.ok(agent.MethodHelpGuide, struct{}{}, &guide)
		if !strings.Contains(guide.Text, "read_only=true") {
			t.Error("stale read-only status")
		}
		for _, m := range agent.Methods() {
			if m.Mutates && has(m.Name) {
				t.Errorf("read-only session offered %s", m.Name)
			}
		}
		h.p.SetReadOnly(false)
	}
}
