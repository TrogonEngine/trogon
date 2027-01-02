//go:build agentapi

package agentapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

const roomDoc = "edit:room.scene"

func reloadTokens() []agentapi.Token {
	return []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: append(allScopes(), agent.ScopeFiles)},
		{AgentID: "b", Token: tokenB, Scopes: allScopes()}, // no files
		{AgentID: "other", Token: tokenR, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles, agent.EditScope("other.scene")}},
	}
}

// moveDoorOnDisk edits the room's file as an agent with a text editor
// would and returns the new content hash.
func moveDoorOnDisk(t *testing.T, path, from, to string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte(from), []byte(to), 1)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func humanEdit(t *testing.T, h *harness, d *document.Document, x float32) {
	t.Helper()
	onApp(t, h, func() {
		if err := d.Edit("human", core.SetField(uuid.MustParse(wsDoor), world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 0, 0}))); err != nil {
			t.Error(err)
		}
	})
}

func TestSceneReload(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens()}, store.NewPlugin())
	d := openDoc(t, h)
	path := ""
	onApp(t, h, func() { path = d.Source().Path })
	a := h.session("a", tokenA)

	// Nothing changed on disk: nothing is reloaded.
	var res agent.SceneReloadResult
	a.ok(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}, &res)
	if res.Reloaded || res.Entities != 1 || res.Path != "room.scene" || res.Revision != 0 {
		t.Fatalf("unchanged: %+v", res)
	}

	hash := moveDoorOnDisk(t, path, "[1,0,0]", "[7,0,0]")
	if e := a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc, Hash: strings.Repeat("0", 64)}, core.CodeConflict); !strings.Contains(e.Message, hash[:12]) {
		t.Errorf("another hash: %s", e.Message)
	}
	if x := doorX(t, h, d); x != 1 {
		t.Fatalf("a refused reload moved the door to %v", x)
	}
	a.ok(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc, Hash: hash}, &res)
	if !res.Reloaded || res.Hash != hash || res.Entities != 1 || res.Revision != 1 || doorX(t, h, d) != 7 {
		t.Fatalf("reloaded: %+v, door at %v", res, doorX(t, h, d))
	}
	// What was read before it is void: the diff says so, the entities carry
	// the new revision, and a batch built on the old one conflicts.
	var diff agent.DiffResult
	a.ok(agent.MethodWorldDiff, agent.DiffParams{World: roomDoc, Since: 0}, &diff)
	if !diff.ResyncRequired {
		t.Errorf("diff across a reload: %+v", diff)
	}
	var got agent.EntityGetResult
	door := uuid.MustParse(wsDoor)
	a.ok(agent.MethodEntityGet, agent.EntityGetParams{World: roomDoc, Entity: door}, &got)
	if got.Entity.Revision != 1 {
		t.Errorf("the door is at revision %d", got.Entity.Revision)
	}
	a.fail(agent.MethodCmdBatch, agent.BatchParams{World: roomDoc, Commands: []agent.BatchCommand{setDoor(1)}, Preconditions: []agent.Precondition{{Entity: door, Rev: 0}}}, core.CodeConflict)

	// Files that cannot replace the document leave it as it is.
	good, _ := os.ReadFile(path)
	for name, tt := range map[string]struct {
		file string
		code core.ErrorCode
	}{
		"cut short":       {`{"schema_version":1,`, core.CodeInvalid},
		"merge markers":   {"<<<<<<< ours\n" + string(good) + "=======\n" + string(good) + ">>>>>>> theirs\n", core.CodeInvalid},
		"a NaN transform": {strings.Replace(string(good), "[7,0,0]", "[1e99,0,0]", 1), core.CodeInvalid},
	} {
		if err := os.WriteFile(path, []byte(tt.file), 0o600); err != nil {
			t.Fatal(err)
		}
		e := h.session("a", tokenA).call(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}).Error
		if e == nil || e.Data.Code != core.CodeBusy { // the first session holds the lease
			t.Fatalf("%s: without the lease: %v", name, e)
		}
		if e := a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}, tt.code); strings.Contains(e.Message, filepath.Dir(path)) {
			t.Errorf("%s: the path leaks: %s", name, e.Message)
		}
		if x := doorX(t, h, d); x != 7 {
			t.Errorf("%s: the door moved to %v", name, x)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}, core.CodeNotFound)
}

func TestSceneReloadDenied(t *testing.T) {
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens()}, store.NewPlugin())
	openDoc(t, h)
	prm := agent.SceneReloadParams{World: roomDoc}
	h.session("b", tokenB).fail(agent.MethodSceneReload, prm, core.CodeDenied)
	h.session("other", tokenR).fail(agent.MethodSceneReload, prm, core.CodeDenied)
	a := h.session("a", tokenA)
	a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: "edit:../room.scene"}, core.CodeInvalid)
	a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: "edit:none.scene"}, core.CodeNotFound)
	a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: "pie"}, core.CodeInvalid)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	if e := a.fail(agent.MethodSceneReload, prm, core.CodeBusy); !slices.Contains(e.Data.Details, "playing") {
		t.Errorf("during Play: %+v", e.Data)
	}
	a.ok(agent.MethodWorldDestroy, agent.WorldParams{World: "pie"}, nil)
	h.p.SetReadOnly(true)
	a.fail(agent.MethodSceneReload, prm, core.CodeDenied)
	a.fail(agent.MethodAssetsReload, agent.AssetsReloadParams{}, core.CodeDenied)
}

// TestSceneReloadDirty: no unsaved change, whoever made it and however, is
// lost to a reload.
func TestSceneReloadDirty(t *testing.T) {
	for name, tt := range map[string]struct {
		edit  func(t *testing.T, h *harness, d *document.Document, a *client)
		human bool
	}{
		"human": {func(t *testing.T, h *harness, d *document.Document, _ *client) { humanEdit(t, h, d, 5) }, true},
		"merge": {func(_ *testing.T, _ *harness, _ *document.Document, a *client) {
			a.ok(agent.MethodWorkspaceFork, agent.ForkParams{World: roomDoc, Workspace: "ws:1"}, nil)
			a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:1", Commands: []agent.BatchCommand{setDoor(5)}}, nil)
			a.ok(agent.MethodWorkspaceMerge, agent.MergeParams{World: "ws:1", IdempotencyKey: "m", Discard: true}, nil)
		}, false},
		"batch": {func(_ *testing.T, _ *harness, _ *document.Document, a *client) {
			a.ok(agent.MethodCmdBatch, agent.BatchParams{World: roomDoc, Commands: []agent.BatchCommand{setDoor(5)}}, nil)
		}, false},
		"structural batch": {func(_ *testing.T, _ *harness, _ *document.Document, a *client) {
			a.ok(agent.MethodCmdBatch, agent.BatchParams{World: roomDoc, Commands: []agent.BatchCommand{setDoor(5), {Op: agent.OpSpawn, Entity: uuid.MustParse("0197a000-0000-7000-8000-00000000e001"), Name: "Extra"}}}, nil)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, agentapi.Config{Tokens: reloadTokens()}, store.NewPlugin())
			d := openDoc(t, h)
			path := ""
			onApp(t, h, func() { path = d.Source().Path })
			a := h.session("a", tokenA)
			tt.edit(t, h, d, a)
			prm := agent.SceneReloadParams{World: roomDoc}
			a.fail(agent.MethodSceneReload, prm, core.CodeConflict) // the file unchanged
			moveDoorOnDisk(t, path, "[1,0,0]", "[7,0,0]")
			e := a.fail(agent.MethodSceneReload, prm, core.CodeConflict)
			if !slices.Contains(e.Data.Details, "dirty") || slices.Contains(e.Data.Details, "human_unsaved") != tt.human {
				t.Errorf("details %v", e.Data.Details)
			}
			if x := doorX(t, h, d); x != 5 {
				t.Errorf("the unsaved edit is lost: the door is at %v", x)
			}
		})
	}
}

// TestSceneReloadHook: the host's hook may put the reload off, and must
// not claim one it did not do.
func TestSceneReloadHook(t *testing.T) {
	var answer error
	skip, calls := false, 0
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens(), ReloadScene: func(d *document.Document, digest [32]byte) error {
		calls++
		if answer != nil || skip {
			return answer
		}
		return d.InspectExternal(digest)
	}}, store.NewPlugin())
	d := openDoc(t, h)
	path := ""
	onApp(t, h, func() { path = d.Source().Path })
	a := h.session("a", tokenA)
	prm := agent.SceneReloadParams{World: roomDoc}
	a.ok(agent.MethodSceneReload, prm, nil)
	if calls != 0 {
		t.Error("the hook ran for an unchanged file")
	}
	moveDoorOnDisk(t, path, "[1,0,0]", "[7,0,0]")
	for _, tt := range []struct {
		err  error
		code core.ErrorCode
	}{{checkout.ErrBusy, core.CodeBusy}, {document.ErrExternal, core.CodeConflict}, {document.ErrPaired, core.CodeConflict},
		{core.Codef(core.CodeQuota, "too big"), core.CodeQuota}, {&os.PathError{Op: "write", Path: "journal", Err: os.ErrPermission}, core.CodeInternal}} {
		onApp(t, h, func() { answer = tt.err })
		a.fail(agent.MethodSceneReload, prm, tt.code)
	}
	onApp(t, h, func() { answer, skip = nil, true })
	a.fail(agent.MethodSceneReload, prm, core.CodeBusy)
	onApp(t, h, func() { skip = false })
	a.ok(agent.MethodSceneReload, prm, nil)
	if x := doorX(t, h, d); x != 7 {
		t.Errorf("door at %v", x)
	}
}

func writeAsset(t *testing.T, root, rel string, guid uuid.UUID) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+".meta", raw(map[string]any{"schema_version": 1, "guid": guid}), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		return
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAssetsReload(t *testing.T) {
	var asked [][]string
	var answer func(ctx context.Context) ([]uuid.UUID, error)
	cfg := agentapi.Config{Tokens: reloadTokens(), AssetRoot: t.TempDir(), ReloadAssets: func(ctx context.Context, paths []string) ([]uuid.UUID, error) {
		asked = append(asked, slices.Clone(paths))
		if answer != nil {
			return answer(ctx)
		}
		return []uuid.UUID{id(3), id(1), id(3)}, nil
	}}
	writeAsset(t, cfg.AssetRoot, "meshes/b.glb", id(1))
	writeAsset(t, cfg.AssetRoot, "meshes/a.glb", id(2))
	h := newHarness(t, cfg, store.NewPlugin())
	a := h.session("a", tokenA)
	var res agent.AssetsReloadResult
	a.ok(agent.MethodAssetsReload, agent.AssetsReloadParams{}, &res)
	if !slices.Equal(asked[0], []string{"meshes/a.glb", "meshes/b.glb"}) || res.Sources != 2 || res.Total != 2 || !slices.Equal(res.Reloaded, []uuid.UUID{id(1), id(3)}) {
		t.Fatalf("everything: asked %v, got %+v", asked, res)
	}
	a.ok(agent.MethodAssetsReload, agent.AssetsReloadParams{Assets: []uuid.UUID{id(1), id(1)}}, &res)
	if !slices.Equal(asked[1], []string{"meshes/b.glb"}) || res.Sources != 1 {
		t.Fatalf("one: asked %v, got %+v", asked[1], res)
	}

	if e := a.fail(agent.MethodAssetsReload, agent.AssetsReloadParams{Assets: []uuid.UUID{id(1), id(8)}}, core.CodeNotFound); !strings.Contains(e.Message, id(8).String()) {
		t.Errorf("unknown: %s", e.Message)
	}
	a.fail(agent.MethodAssetsReload, agent.AssetsReloadParams{Assets: make([]uuid.UUID, 1001)}, core.CodeQuota)
	a.fail(agent.MethodAssetsReload, map[string]any{"paths": []string{"../x"}}, core.CodeInvalid)
	h.session("b", tokenB).fail(agent.MethodAssetsReload, agent.AssetsReloadParams{}, core.CodeDenied)
	if len(asked) != 2 {
		t.Fatalf("a refused call reached the host: %v", asked)
	}
	for err, code := range map[error]core.ErrorCode{
		errors.New("decoder broke"):              core.CodeInternal,
		core.Codef(core.CodeInvalid, "bad mesh"): core.CodeInvalid,
		context.DeadlineExceeded:                 core.CodeQuota,
		context.Canceled:                         core.CodeRestarting,
	} {
		answer = func(context.Context) ([]uuid.UUID, error) { return nil, err }
		h.session("a", tokenA).fail(agent.MethodAssetsReload, agent.AssetsReloadParams{}, code)
	}

	// One reload at a time.
	b := h.session("a", tokenA)
	answer = func(context.Context) ([]uuid.UUID, error) {
		b.fail(agent.MethodAssetsReload, agent.AssetsReloadParams{}, core.CodeBusy)
		return make([]uuid.UUID, 0), nil
	}
	a.ok(agent.MethodAssetsReload, agent.AssetsReloadParams{}, &res)
	if res.Total != 0 || res.Reloaded == nil {
		t.Errorf("nothing loaded: %+v", res)
	}

	// Without the hook the host says so.
	newHarness(t, agentapi.Config{Tokens: reloadTokens(), AssetRoot: cfg.AssetRoot}).session("a", tokenA).
		fail(agent.MethodAssetsReload, agent.AssetsReloadParams{}, core.CodeNotFound)
}

// TestAssetsReloadDirtyScene: an open document with unsaved changes is
// refused by name, and left out of a reload of everything.
func TestAssetsReloadDirtyScene(t *testing.T) {
	var asked []string
	root := t.TempDir()
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens(), AssetRoot: root, ReloadAssets: func(_ context.Context, paths []string) ([]uuid.UUID, error) {
		asked = slices.Clone(paths)
		return nil, nil
	}}, store.NewPlugin())
	scene := `{"schema_version":1,"entities":[{"id":"` + wsDoor + `","components":{"world.transform":{"position":[1,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}}}]}`
	if err := os.WriteFile(filepath.Join(root, "room.scene"), []byte(scene), 0o600); err != nil {
		t.Fatal(err)
	}
	writeAsset(t, root, "room.scene", id(1))
	writeAsset(t, root, "other/room.scene", id(2))
	writeAsset(t, root, "a.png", id(3))
	var d *document.Document
	onApp(t, h, func() {
		var err error
		if d, err = document.Open(h.app, root, "room.scene", false); err != nil {
			t.Error(err)
		}
	})
	a := h.session("a", tokenA)
	var res agent.AssetsReloadResult
	a.ok(agent.MethodAssetsReload, agent.AssetsReloadParams{}, &res)
	if len(asked) != 3 || res.Skipped != nil {
		t.Fatalf("clean: asked %v, %+v", asked, res)
	}
	humanEdit(t, h, d, 5)
	a.ok(agent.MethodAssetsReload, agent.AssetsReloadParams{}, &res)
	if !slices.Equal(asked, []string{"a.png", "other/room.scene"}) || !slices.Equal(res.Skipped, []string{"room.scene"}) || res.Sources != 2 {
		t.Fatalf("dirty: asked %v, %+v", asked, res)
	}
	asked = nil
	if e := a.fail(agent.MethodAssetsReload, agent.AssetsReloadParams{Assets: []uuid.UUID{id(1), id(3)}}, core.CodeConflict); !slices.Contains(e.Data.Details, "dirty") || asked != nil {
		t.Errorf("named: %+v, asked %v", e.Data, asked)
	}
	if x := doorX(t, h, d); x != 5 {
		t.Errorf("the edit is lost: %v", x)
	}
}

// A prefab that changed on disk brings the scene that uses it along.
func TestSceneReloadPrefab(t *testing.T) {
	skip := true
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens(), ReloadScene: func(d *document.Document, digest [32]byte) error {
		if skip {
			return nil
		}
		return d.InspectExternal(digest)
	}}, store.NewPlugin())
	d := openDoc(t, h)
	path := ""
	onApp(t, h, func() {
		path = filepath.Join(filepath.Dir(d.Source().Path), "door.prefab")
		_, err := d.MakePrefab("door.prefab", []uuid.UUID{uuid.MustParse(wsDoor)})
		if err := errors.Join(err, d.Save()); err != nil {
			t.Error(err)
		}
	})
	a := h.session("a", tokenA)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	a.fail(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}, core.CodeBusy)
	onApp(t, h, func() { skip = false })
	for _, want := range []bool{true, false} {
		var res agent.SceneReloadResult
		a.ok(agent.MethodSceneReload, agent.SceneReloadParams{World: roomDoc}, &res)
		if res.Reloaded != want || res.Entities != 1 {
			t.Fatalf("reloaded, want %v: %+v", want, res)
		}
	}
}
