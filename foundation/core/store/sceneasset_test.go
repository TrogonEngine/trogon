package store_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// importInput is an assets.ImportInput over an in-memory asset tree, the
// way the bake library serves one: sources by GUID, emitted assets
// encoded and decoded through their container.
type importInput struct {
	t        *testing.T
	path     string
	guid     assets.GUID
	settings []byte
	files    map[assets.GUID]string // GUID -> JSON; the path is "<guid>.prefab"
	src      string
	read     []assets.GUID // ReadSource calls, in order
	emitted  [][]byte
	warnings []string
}

func (in *importInput) Path() string      { return in.path }
func (in *importInput) GUID() assets.GUID { return in.guid }
func (in *importInput) Source() []byte    { return []byte(in.src) }
func (in *importInput) Settings() []byte  { return in.settings }
func (in *importInput) ReadSource(g assets.GUID) (string, []byte, error) {
	in.read = append(in.read, g)
	data, ok := in.files[g]
	if !ok {
		return "", nil, assets.NotFound(g)
	}
	return g.String() + ".prefab", []byte(data), nil
}
func (in *importInput) Emit(name string, a assets.Asset) assets.GUID {
	if name != "" {
		in.t.Fatalf("emitted sub-asset %q", name)
	}
	data, err := assets.Encode(in.guid, a)
	if err != nil {
		in.t.Fatal(err)
	}
	in.emitted = append(in.emitted, data)
	return in.guid
}
func (in *importInput) Warn(format string, args ...any) {
	in.warnings = append(in.warnings, fmt.Sprintf(format, args...))
}

// scene decodes the one emitted asset.
func (in *importInput) scene() *assets.Scene {
	in.t.Helper()
	if len(in.emitted) != 1 {
		in.t.Fatalf("%d assets emitted, want 1", len(in.emitted))
	}
	g, a, err := assets.Decode(in.emitted[0], assets.DefaultLimits())
	if err != nil {
		in.t.Fatal(err)
	}
	if g != in.guid || a.Kind() != assets.KindScene {
		in.t.Fatalf("emitted %s %s", g, a.Kind())
	}
	return a.(*assets.Scene)
}

func guid(n int) assets.GUID { return assets.GUID(worldtest.ID(1000 + n)) }

func idOf(n int) string { return worldtest.ID(n).String() }

// Prefab and scene files for the tests: a chair with a nested cushion,
// and a room with two chairs, one with an override and one with an
// override of an entity the chair does not have.
var (
	cushionGUID = guid(1)
	chairGUID   = guid(2)
)

func cushionJSON(kind int) string {
	return fmt.Sprintf(`{
  "schema_version": 1,
  "entities": [
    {"id": %q, "components": {
      "world.transform": {"position": [0, 0.1, 0], "rotation": [0, 0, 0, 1], "scale": [1, 1, 1]},
      "worldtest.marker": {"kind": %d}
    }}
  ]
}
`, idOf(20), kind)
}

func chairJSON() string {
	return fmt.Sprintf(`{
  "schema_version": 1,
  "entities": [
    {"id": %[1]q, "components": {
      "world.name": {"text": "chair"},
      "world.transform": {"position": [0, 0, 0], "rotation": [0, 0, 0, 1], "scale": [1, 1, 1]},
      "worldtest.body": {"mass": 2, "target": %[2]q, "folder": 4}
    }},
    {"id": %[2]q, "components": {
      "world.parent": {"entity": %[1]q},
      "world.transform": {"position": [0, 0.5, 0], "rotation": [0, 0, 0, 1], "scale": [1, 1, 1]}
    }}
  ],
  "instances": [
    {"id": %[3]q, "prefab": %[4]q, "parent": %[2]q}
  ]
}
`, idOf(10), idOf(11), idOf(12), cushionGUID)
}

func roomJSON() string {
	return fmt.Sprintf(`{
  "schema_version": 1,
  "entities": [
    {"id": %[1]q, "components": {
      "gone.plugin": {"a": 1},
      "world.editor_info": {"folder": 3, "locked": true},
      "world.name": {"text": "floor"},
      "world.transform": {"position": [0, -1, 0], "rotation": [0, 0, 0, 1], "scale": [10, 1, 10]}
    }}
  ],
  "instances": [
    {"id": %[2]q, "prefab": %[4]q, "parent": %[1]q, "overrides": [
      {"entity": %[5]q, "component": "worldtest.body", "field": "mass", "value": 5}
    ]},
    {"id": %[3]q, "prefab": %[4]q, "overrides": [
      {"entity": %[6]q, "component": "world.transform", "field": "position", "value": [1, 2, 3]}
    ]}
  ]
}
`, idOf(1), idOf(2), idOf(3), chairGUID, idOf(10), idOf(99))
}

func newInput(t *testing.T, src string, files map[assets.GUID]string) *importInput {
	return &importInput{t: t, path: "levels/room.scene", guid: guid(100), src: src, files: files}
}

func library() map[assets.GUID]string {
	return map[assets.GUID]string{cushionGUID: cushionJSON(7), chairGUID: chairJSON()}
}

// loadJSON is the JSON path: parse, expand, instantiate, as a tool that
// reads scene files directly would.
func loadJSON(t *testing.T, types *cw.Types, src string, files map[assets.GUID]string) cw.Store {
	t.Helper()
	sc, err := cw.ParseScene([]byte(src), types, cw.SceneMigrations())
	if err != nil {
		t.Fatal(err)
	}
	flat, _, err := cw.Expand(sc, func(g uuid.UUID) (*cw.Scene, bool) {
		data, ok := files[assets.GUID(g)]
		if !ok {
			return nil, false
		}
		p, err := cw.ParseScene([]byte(data), types, cw.SceneMigrations())
		if err != nil {
			t.Fatal(err)
		}
		return p, true
	}, types)
	if err != nil {
		t.Fatal(err)
	}
	s := store.NewStore(types)
	if _, err := cw.Instantiate(s, flat, core.ScenePersist); err != nil {
		t.Fatal(err)
	}
	return s
}

func hashOf(s cw.Store) uint64 {
	h := core.NewStateHasher(0)
	cw.HashStore(s, &h)
	return h.Sum64()
}

// TestSceneImportMatchesJSON: a scene baked by the importer (expanded
// prefabs, nested and overridden) loads into a store that is
// byte-identical, in the baked encoding, to the same scene loaded from
// its JSON, and hashes the same. Its prefabs were read by GUID, so they
// are dependencies; editor fields were stripped; baking is deterministic.
func TestSceneImportMatchesJSON(t *testing.T) {
	types := worldtest.NewTypes()
	imp := store.NewSceneImporter(types)
	in := newInput(t, roomJSON(), library())
	if err := imp.Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	baked := store.NewStore(types)
	if err := store.LoadScene(baked, in.scene()); err != nil {
		t.Fatal(err)
	}
	direct := loadJSON(t, types, roomJSON(), library())

	// 1 floor + 2 chairs of (2 entities + 1 cushion).
	if baked.Len() != 7 || direct.Len() != 7 {
		t.Fatalf("baked %d entities, JSON %d, want 7", baked.Len(), direct.Len())
	}
	a := cw.AppendWorld(nil, direct, core.BakedPersist)
	b := cw.AppendWorld(nil, baked, core.BakedPersist)
	if !bytes.Equal(a, b) {
		t.Fatal("the baked scene and the JSON scene encode differently")
	}
	if hashOf(direct) != hashOf(baked) {
		t.Fatal("the baked scene and the JSON scene hash differently")
	}
	// The override reached the first chair, nested in the room's space.
	chair := cw.SubID(worldtest.ID(2), worldtest.ID(10))
	e, ok := baked.Lookup(chair)
	if !ok {
		t.Fatal("the first chair is missing")
	}
	body := baked.Get(e, worldtest.BodyComponentID).(*worldtest.Body)
	if body.Mass != 5 || body.Target != cw.SubID(worldtest.ID(2), worldtest.ID(11)) {
		t.Fatalf("first chair body %+v", body)
	}
	if body.Folder != 0 {
		t.Error("an editor field survived the bake")
	}
	if baked.Has(baked.At(0), cw.EditorInfoComponentID) {
		t.Error("an editor-only component survived the bake")
	}
	// The prefabs were read by GUID: the bake library records them as
	// dependencies of the scene.
	if !slices.Contains(in.read, chairGUID) || !slices.Contains(in.read, cushionGUID) {
		t.Fatalf("prefabs read: %v", in.read)
	}
	// The orphaned override and the unknown component are warnings.
	if len(in.warnings) != 2 || !strings.Contains(in.warnings[0], "orphan_override") || !strings.Contains(in.warnings[1], "1 components") {
		t.Fatalf("warnings %q", in.warnings)
	}
	// The baked scene keeps its diagnostics for world.diagnostics.
	diags, err := store.SceneDiagnostics(in.scene())
	if err != nil {
		t.Fatal(err)
	}
	if len(diags) != 1 || diags[0].Kind != "orphan_override" || diags[0].Instance != worldtest.ID(3) || diags[0].Entity != worldtest.ID(99) {
		t.Fatalf("baked diagnostics %+v", diags)
	}
	// Deterministic: a second import gives the same bytes.
	again := newInput(t, roomJSON(), library())
	if err := imp.Import(context.Background(), again); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(in.emitted[0], again.emitted[0]) {
		t.Fatal("two imports of one scene differ")
	}
}

// TestSceneImportErrors: prefab cycles (direct and indirect), nesting
// past world.MaxPrefabDepth, missing and broken prefabs, bad scene files
// and unknown settings fail the import with an error naming the cause,
// and nothing is emitted.
func TestSceneImportErrors(t *testing.T) {
	types := worldtest.NewTypes()
	imp := store.NewSceneImporter(types)
	instance := func(id int, prefab assets.GUID) string {
		return fmt.Sprintf(`{"schema_version": 1, "entities": [], "instances": [{"id": %q, "prefab": %q}]}`, idOf(id), prefab)
	}
	// A chain of prefabs, each instancing the next.
	chain := func(n int) map[assets.GUID]string {
		files := map[assets.GUID]string{}
		for i := range n {
			files[guid(200+i)] = instance(300+i, guid(200+i+1))
		}
		files[guid(200+n)] = cushionJSON(1)
		return files
	}
	deep := chain(cw.MaxPrefabDepth + 1)
	if err := imp.Import(context.Background(), newInput(t, instance(1, guid(200)), chain(cw.MaxPrefabDepth-1))); err != nil {
		t.Fatalf("nesting %d deep: %v", cw.MaxPrefabDepth, err)
	}
	for _, tc := range []struct {
		name, src string
		files     map[assets.GUID]string
		settings  string
		want      string
	}{
		{"direct cycle", instance(1, guid(1)), map[assets.GUID]string{guid(1): instance(2, guid(1))}, "", "contains itself"},
		{"indirect cycle", instance(1, guid(1)), map[assets.GUID]string{guid(1): instance(2, guid(2)), guid(2): instance(3, guid(1))}, "", "contains itself"},
		{"too deep", instance(1, guid(200)), deep, "", "deeper than"},
		{"missing prefab", instance(1, guid(9)), nil, "", "not found"},
		{"broken prefab", instance(1, guid(9)), map[assets.GUID]string{guid(9): `{"schema_version": 1, "entities": [`}, "", "prefab " + guid(9).String() + ".prefab"},
		{"bad scene", `{"schema_version": 1, "entities": [{"id": "nope"}]}`, nil, "", "entity id"},
		{"newer scene", `{"schema_version": 99, "entities": []}`, nil, "", "newer"},
		{"duplicate entity", fmt.Sprintf(`{"schema_version": 1, "entities": [{"id": %[1]q, "components": {}}], "instances": [{"id": %[2]q, "prefab": %[3]q, "added": [{"id": %[1]q, "components": {}}]}]}`, idOf(20), idOf(5), cushionGUID), library(), "", "twice"},
		{"unknown setting", roomJSON(), library(), `{"scale": 2}`, "settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := newInput(t, tc.src, tc.files)
			in.settings = []byte(tc.settings)
			err := imp.Import(context.Background(), in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error with %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), in.path) {
				t.Errorf("the error does not name the file: %v", err)
			}
			if len(in.emitted) != 0 {
				t.Error("a failed import emitted an asset")
			}
		})
	}
}

// TestLoadSceneChecks: a baked scene of another format version, without
// its world chunk, or with bad world data does not load.
func TestLoadSceneChecks(t *testing.T) {
	types := worldtest.NewTypes()
	in := newInput(t, cushionJSON(3), nil)
	if err := store.NewSceneImporter(types).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	good := in.scene().Container
	data, _ := good.Chunk(store.ChunkWorld())
	for _, tc := range []struct {
		name string
		c    *assets.Container
		want error
	}{
		{"newer format", &assets.Container{Kind: assets.KindScene, FormatVersion: store.SceneFormatVersion + 1, Chunks: good.Chunks}, assets.ErrVersion},
		{"no world chunk", &assets.Container{Kind: assets.KindScene, FormatVersion: store.SceneFormatVersion}, assets.ErrCorrupt},
		{"truncated world", &assets.Container{Kind: assets.KindScene, FormatVersion: store.SceneFormatVersion, Chunks: []assets.Chunk{{Tag: store.ChunkWorld(), Data: data[:len(data)-1]}}}, cw.ErrSnapshot},
		{"not a scene", &assets.Container{Kind: assets.KindBlob}, assets.ErrKind},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.LoadScene(store.NewStore(types), &assets.Scene{Container: tc.c}); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

// TestPluginSceneImporter: the plugin's importer imports with the App's
// component types, those of other plugins included, from Init on, and its
// version (part of the bake cache key) changes with the types. Binding a
// world to a scene needs the asset registry.
func TestPluginSceneImporter(t *testing.T) {
	p := store.NewPlugin()
	imp := p.SceneImporter()
	if err := imp.Import(context.Background(), newInput(t, cushionJSON(1), nil)); err == nil {
		t.Fatal("imported before the App started")
	}
	unbound := imp.Version()
	app := core.NewApp(p, &game{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	in := newInput(t, cushionJSON(1), nil)
	if err := imp.Import(context.Background(), in); err != nil {
		t.Fatal(err) // worldtest.marker is the game plugin's type
	}
	if v := imp.Version(); v == unbound || v != store.NewSceneImporter(worldtest.NewTypes()).Version() {
		t.Errorf("version %d; unbound %d", v, unbound)
	}
	// Without the asset registry a world cannot be bound to a scene.
	w, _ := createWorld(t, app, "edit:room", core.WorldEdit)
	if err := store.BindScene(w, guid(100)); core.CodeOf(err) != core.CodeInvalid {
		t.Errorf("BindScene without assets: %v", err)
	}
	if _, ok := store.SceneStatus(w); ok {
		t.Error("an unbound world has a scene status")
	}
	engineOnly := cw.NewTypes()
	for _, ct := range cw.EngineTypes() {
		if err := engineOnly.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	if store.NewSceneImporter(engineOnly).Version() == imp.Version() {
		t.Error("the version does not depend on the component types")
	}
}
