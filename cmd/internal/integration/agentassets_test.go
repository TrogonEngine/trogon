//go:build agentapi

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/store"
)

var (
	diagSceneGUID  = assets.MustParseGUID("6c1b5f0e-0d1e-4a4e-9f43-0a5d2a3c7b11")
	diagPrefabGUID = assets.MustParseGUID("6c1b5f0e-0d1e-4a4e-9f43-0a5d2a3c7b12")
)

// shelfJSON is a prefab: a frame (40), a board on it (41) and a book on
// the board (42).
func shelfJSON() string {
	return fmt.Sprintf(`{"schema_version": 1, "entities": [
  {"id": %[1]q, "components": {"world.name": {"text": "frame"}, %[4]s}},
  {"id": %[2]q, "components": {"world.name": {"text": "board"}, "world.parent": {"entity": %[1]q}, %[5]s}},
  {"id": %[3]q, "components": {"world.name": {"text": "book"}, "world.parent": {"entity": %[2]q}, %[5]s}}
]}
`, sceneID(40), sceneID(41), sceneID(42), xform(0, 0, 0), xform(0, 0.5, 0))
}

// libraryJSON is a scene: a floor, and a shelf on it whose instance
// removes the board (so the book is re-homed to the frame) and overrides
// an entity the prefab does not have (an orphaned override).
func libraryJSON() string {
	return fmt.Sprintf(`{"schema_version": 1, "entities": [
  {"id": %[1]q, "components": {"world.name": {"text": "floor"}, %[2]s}}
], "instances": [
  {"id": %[3]q, "prefab": %[4]q, "parent": %[1]q, "removed": [%[5]q], "overrides": [
    {"entity": %[6]q, "component": "world.transform", "field": "position", "value": [2, 0, 0]}
  ]}
]}
`, sceneID(1), xform(0, 0, 0), sceneID(2), diagPrefabGUID, sceneID(41), sceneID(99))
}

// TestAgentPrefabDiagnosticsAndDuplicate (blueprint §10, §15.7):
//
//   - world.diagnostics lists what the prefab expansion of the scene a
//     world was built from kept or repaired: here a re-homed child and an
//     orphaned override.
//   - assets.duplicate copies the scene under a new GUID with new entity
//     and instance IDs and the references inside it remapped; the copy
//     bakes and builds a world with the same shape and no shared ID. It
//     needs the files scope, refuses to overwrite, and a plain asset is
//     copied byte for byte.
func TestAgentPrefabDiagnosticsAndDuplicate(t *testing.T) {
	root := t.TempDir()
	write := func(p, data string, guid assets.GUID, importer string) {
		t.Helper()
		writeSceneFile(t, root, p, data)
		meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: guid, Importer: importer}).Marshal()
		if err != nil {
			t.Fatal(err)
		}
		writeSceneFile(t, root, p+bake.MetaExt, string(meta))
	}
	write("levels/library.scene", libraryJSON(), diagSceneGUID, "world.scene")
	write("prefabs/shelf.prefab", shelfJSON(), diagPrefabGUID, "world.scene")
	matGUID := assets.MustParseGUID("6c1b5f0e-0d1e-4a4e-9f43-0a5d2a3c7b13")
	const mat = `{"schema_version": 1, "base_color": [0.5, 0.4, 0.3, 1]}` + "\n"
	write("materials/wood.material", mat, matGUID, "material")

	quiet := slog.New(slog.DiscardHandler)
	wp := store.NewPlugin()
	b, err := bake.Open(bake.Config{Root: root, Importers: append(bake.DefaultImporters(), bake.Adapt(wp.SceneImporter())), Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	ap := assetsplugin.NewPlugin(assetsplugin.Config{Source: b, Log: quiet})
	const files = "token-ffffffffffffffff"
	api := agentapi.NewPlugin(agentapi.Config{StepOnly: true, AssetRoot: root, Tokens: []agentapi.Token{
		{AgentID: "a", Token: token, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeEditAll}},
		{AgentID: "f", Token: files, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles}},
	}})
	app := core.NewApp(wp, ap, api)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	group := core.NewTaskGroup(context.Background(), "test.driver", nil)
	if err := group.Go("drive", func(ctx context.Context) error { return api.Driver(time.Millisecond).Drive(ctx, app) }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := group.Shutdown(10 * time.Second); err != nil {
			t.Errorf("driver: %v", err)
		}
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)

	// build creates a world through the API and binds it to a scene,
	// then waits until world.diagnostics reports the scene's expansion.
	build := func(name string, scene assets.GUID) agent.DiagnosticsResult {
		t.Helper()
		c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: name}, nil)
		if err := app.Do(context.Background(), func() error {
			w, ok := app.World(name)
			if !ok {
				return fmt.Errorf("no world %q", name)
			}
			return store.BindScene(w, scene)
		}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			var d agent.DiagnosticsResult
			c.ok(agent.MethodWorldDiagnostics, agent.DiagnosticsParams{World: name}, &d)
			if len(d.Diagnostics) > 0 || time.Now().After(deadline) {
				return d
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	d := build("edit:library", diagSceneGUID)
	kinds := map[string]agent.Diagnostic{}
	for _, x := range d.Diagnostics {
		kinds[x.Kind] = x
		if x.Instance != sceneID(2) || x.Scene != diagSceneGUID.UUID() || x.Detail.Source != "scene" || x.Detail.Text == "" {
			t.Errorf("diagnostic %+v: want instance %s, scene %s, untrusted detail", x, sceneID(2), diagSceneGUID)
		}
	}
	if len(d.Diagnostics) != 2 || kinds[agent.DiagRehomed].Entity != sceneID(42) || kinds[agent.DiagOrphanOverride].Entity != sceneID(99) {
		t.Fatalf("diagnostics %+v: want the book re-homed and the override of 99 orphaned", d.Diagnostics)
	}
	var lim agent.DiagnosticsResult
	c.ok(agent.MethodWorldDiagnostics, agent.DiagnosticsParams{World: "edit:library", Limit: 1}, &lim)
	if len(lim.Diagnostics) != 1 || !lim.Truncated {
		t.Errorf("limit 1: %+v", lim)
	}
	// The book is in the world, under the frame of the instance.
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:library"}, &tree)
	if tree.Total != 3 {
		t.Fatalf("library world has %d entities, want floor, frame and book", tree.Total)
	}

	// assets.duplicate needs the files scope.
	dup := agent.DuplicateParams{Asset: diagSceneGUID.UUID(), To: "levels/library-copy.scene"}
	c.fail(agent.MethodAssetsDuplicate, dup, core.CodeDenied)
	fc := connect(t, api)
	fc.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "f", Token: files, APIVersion: agent.APIVersion}, nil)
	var res agent.DuplicateResult
	fc.ok(agent.MethodAssetsDuplicate, dup, &res)
	if res.From != "levels/library.scene" || res.Path != dup.To || res.Asset == diagSceneGUID.UUID() || res.Asset == (uuid.UUID{}) || res.Reminted != 2 {
		t.Fatalf("duplicate: %+v; want a new GUID and 2 IDs (floor, instance) reminted", res)
	}
	var meta bake.Meta
	mb, err := os.ReadFile(filepath.Join(root, "levels", "library-copy.scene.meta"))
	if err != nil || json.Unmarshal(mb, &meta) != nil || meta.GUID.UUID() != res.Asset || meta.Importer != "world.scene" {
		t.Fatalf("the copy's .meta %s (%v): want GUID %s, importer world.scene", mb, err, res.Asset)
	}
	fc.fail(agent.MethodAssetsDuplicate, dup, core.CodeInvalid)                                                                    // exists
	fc.fail(agent.MethodAssetsDuplicate, agent.DuplicateParams{Asset: diagSceneGUID.UUID(), To: "../out.scene"}, core.CodeInvalid) // outside the root
	fc.fail(agent.MethodAssetsDuplicate, agent.DuplicateParams{Asset: diagSceneGUID.UUID(), To: "levels/x.prefab"}, core.CodeInvalid)
	fc.fail(agent.MethodAssetsDuplicate, agent.DuplicateParams{Asset: sceneID(7), To: "levels/x.scene"}, core.CodeNotFound)

	// A plain asset: same bytes, same importer, new GUID.
	var mres agent.DuplicateResult
	fc.ok(agent.MethodAssetsDuplicate, agent.DuplicateParams{Asset: matGUID.UUID(), To: "materials/oak.material"}, &mres)
	if got, _ := os.ReadFile(filepath.Join(root, "materials", "oak.material")); string(got) != mat || mres.Reminted != 0 {
		t.Errorf("material copy %q, reminted %d", got, mres.Reminted)
	}

	// The copy bakes: the baker sees the new files on its next scan.
	if err := b.Scan(); err != nil {
		t.Fatal(err)
	}
	if p := b.Problems(); len(p) != 0 {
		t.Fatalf("bake problems after the copy: %v", p)
	}
	copyDiags := build("edit:library-copy", assets.GUID(res.Asset))
	if len(copyDiags.Diagnostics) != 2 {
		t.Fatalf("the copy's diagnostics %+v: want the same two", copyDiags.Diagnostics)
	}
	var copyTree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "edit:library-copy"}, &copyTree)
	if copyTree.Total != 3 {
		t.Fatalf("the copy's world has %d entities, want 3", copyTree.Total)
	}
	orig := map[uuid.UUID]bool{}
	for _, n := range tree.Entities {
		orig[n.ID] = true
	}
	names := map[string]uuid.UUID{}
	for _, n := range copyTree.Entities {
		if orig[n.ID] {
			t.Errorf("the copy shares entity ID %s (%s) with the original", n.ID, n.Name.Text)
		}
		names[n.Name.Text] = n.ID
	}
	for _, n := range copyTree.Entities {
		if n.Name.Text == "frame" && n.Parent != names["floor"] {
			t.Errorf("the copy's frame hangs from %s, want the copy's floor %s", n.Parent, names["floor"])
		}
	}

	// The browser and tools see the same paths, including unbaked moves.
	c.fail(agent.MethodAssetsList, agent.AssetListParams{}, core.CodeDenied)
	var page agent.AssetListResult
	fc.ok(agent.MethodAssetsList, agent.AssetListParams{Prefix: "materials/", Importer: "material", Limit: 1}, &page)
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].Asset != mres.Asset {
		t.Fatal(page)
	}
	q := agent.AssetMoveParams{Asset: mres.Asset, To: "materials/Oak.material"}
	api.SetReadOnly(true)
	fc.fail(agent.MethodAssetsMove, q, core.CodeDenied)
	fc.ok(agent.MethodAssetsList, agent.AssetListParams{Asset: mres.Asset}, &page)
	if page.Total != 1 {
		t.Fatal(page)
	}
	api.SetReadOnly(false)
	fc.fail(agent.MethodAssetsMove, agent.AssetMoveParams{Asset: mres.Asset, To: "../escape.material"}, core.CodeInvalid)
	var moved agent.AssetEntry
	fc.ok(agent.MethodAssetsMove, q, &moved)
	if moved.Asset != mres.Asset || moved.Path != q.To {
		t.Fatal(moved)
	}
	fc.fail(agent.MethodAssetsDelete, agent.AssetDeleteParams{Asset: mres.Asset, Path: mres.Path}, core.CodeConflict)
	fc.fail(agent.MethodAssetsDelete, agent.AssetDeleteParams{Asset: diagPrefabGUID.UUID(), Path: "prefabs/shelf.prefab"}, core.CodeConflict)
	var deleted agent.AssetDeleteResult
	fc.ok(agent.MethodAssetsDelete, agent.AssetDeleteParams{Asset: mres.Asset, Path: q.To}, &deleted)
	if deleted.Asset != mres.Asset {
		t.Fatal(deleted)
	}
	for _, suffix := range []string{"", ".meta"} {
		if _, err := os.Stat(filepath.Join(root, q.To+suffix)); !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(filepath.Join(root, deleted.Archive+suffix)); err != nil || suffix == "" && string(data) != mat {
			t.Fatal(err, string(data))
		}
	}
	fc.ok(agent.MethodAssetsList, agent.AssetListParams{Asset: mres.Asset}, &page)
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatal(page)
	}
	if err := b.Scan(); err != nil || len(b.Problems()) > 0 {
		t.Fatal(err, b.Problems())
	}
}
