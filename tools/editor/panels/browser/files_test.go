package browser

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func newProject(t *testing.T) *os.Root {
	t.Helper()
	root, _ := setup(t)
	if err := root.Mkdir("assets", 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// A shader of assets/ names files from there, as it does for the baker.
func TestIncludeFromAssets(t *testing.T) {
	r, _ := setup(t)
	linkOK(t, r.MkdirAll("assets/lib", 0o755))
	linkOK(t, r.Mkdir("assets/fx", 0o755))
	linkOK(t, r.WriteFile("assets/lib/noise.wgsl", []byte("fn noise() -> f32 { return 1.0; }\n"), 0o644))
	src := filepath.Join(t.TempDir(), "wave.wgsl")
	linkOK(t, os.WriteFile(src, []byte("#include \"/lib/noise.wgsl\"\nfn wave() -> f32 { return noise(); }\n"), 0o644))
	it, err := ImportFile(t.Context(), r, "assets/fx", src)
	linkOK(t, err)
	cp, err := Duplicate(t.Context(), r, it, nil)
	linkOK(t, err)
	if string(contents(t, r, cp.Path)) != string(contents(t, r, "assets/fx/wave.wgsl")) {
		t.Fatal("the copy differs")
	}
	g, err := Inspect(t.Context(), r)
	linkOK(t, err)
	if n := len(g.Consumers["assets/lib/noise.wgsl"]); n != 2 {
		t.Fatal("used", n, "times")
	}
}

func TestImportFile(t *testing.T) {
	root := newProject(t)
	src := func(name string) string { return filepath.Join("testdata", "import", name) }
	tex, err := ImportFile(t.Context(), root, "assets", src("checker.png"))
	if err != nil || tex.Path != "assets/checker.png" || tex.ID.IsZero() || tex.Importer != "texture" {
		t.Fatal(tex, err)
	}
	again, err := ImportFile(t.Context(), root, "assets", src("checker.png"))
	if err != nil || again.Path != "assets/checker 2.png" || again.ID == tex.ID {
		t.Fatal(again, err)
	}
	model, err := ImportFile(t.Context(), root, "assets", src("tri.gltf"))
	if err != nil || model.Path != "assets/tri.gltf" {
		t.Fatal(model, err)
	}
	if b, err := root.ReadFile("assets/buffers/tri.bin"); err != nil || len(b) != 44 {
		t.Fatal("buffer not copied", err)
	}
	if _, bounds, err := Mesh(t.Context(), root, model); err != nil || bounds.Max[0] != 1 {
		t.Fatal(bounds, err)
	}
	// A second copy shares the identical buffer.
	if second, err := ImportFile(t.Context(), root, "assets", src("tri.gltf")); err != nil || second.Path != "assets/tri 2.gltf" {
		t.Fatal(second, err)
	}
	if err := root.WriteFile("assets/buffers/tri.bin", []byte("different"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportFile(t.Context(), root, "assets", src("tri.gltf")); err == nil || !strings.Contains(err.Error(), "different") {
		t.Fatal(err)
	}
	if _, err := root.Stat("assets/tri 3.gltf"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("a refused import left its model", err)
	}
	// A screen has no importer and is copied as it is.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hud.screen"), []byte(`Text { text: "hi" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if hud, err := ImportFile(t.Context(), root, "assets", filepath.Join(dir, "hud.screen")); err != nil || hud.Path != "assets/hud.screen" || !hud.ID.IsZero() {
		t.Fatal(hud, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportFile(t.Context(), root, "assets", filepath.Join(dir, "notes.txt")); err == nil {
		t.Fatal("imported a text file")
	}
	list, err := List(root)
	if err != nil || len(list) != 4 {
		t.Fatal(list, err)
	}
}

func TestDuplicate(t *testing.T) {
	root := newProject(t)
	tex, err := ImportFile(t.Context(), root, "assets", filepath.Join("testdata", "import", "checker.png"))
	if err != nil {
		t.Fatal(err)
	}
	mat, err := Import(t.Context(), root, "assets/coat.material", fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, tex.ID))
	if err != nil {
		t.Fatal(err)
	}
	cp, err := Duplicate(t.Context(), root, mat, nil)
	if err != nil || cp.Path != "assets/coat copy.material" || cp.ID == mat.ID || cp.ID.IsZero() || cp.Importer != "material" {
		t.Fatal(cp, err)
	}
	if again, err := Duplicate(t.Context(), root, mat, nil); err != nil || again.Path != "assets/coat copy 2.material" {
		t.Fatal(again, err)
	}
	// The copy uses the same texture and draws.
	index, err := Inspect(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if users := index.Consumers[tex.Path]; len(users) != 3 {
		t.Fatal(users)
	}
	if _, err := Thumbnail(t.Context(), root, cp); err != nil {
		t.Fatal(err)
	}
	// A scene's copy gets new entity IDs, with its links remapped.
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	parent, child := uuid.NewV4(), uuid.NewV4()
	sc := &world.Scene{Entities: []world.SceneEntity{
		{ID: parent},
		{ID: child, Components: []world.SceneComponent{{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(parent)}}}}},
	}}
	data, err := world.MarshalScene(sc, types)
	if err != nil {
		t.Fatal(err)
	}
	side, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.NewGUID()}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(root.WriteFile("assets/room.scene", data, 0o644), root.WriteFile("assets/room.scene.meta", side, 0o644)); err != nil {
		t.Fatal(err)
	}
	items, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	var room Item
	for _, it := range items {
		if it.Path == "assets/room.scene" {
			room = it
		}
	}
	copyScene, err := Duplicate(t.Context(), root, room, types)
	if err != nil {
		t.Fatal(err)
	}
	b, err := root.ReadFile(copyScene.Path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := world.ParseScene(b, types, world.SceneMigrations())
	if err != nil || len(got.Entities) != 2 {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(parent.String())) || bytes.Contains(b, []byte(child.String())) {
		t.Fatal("the copy kept the original entity IDs")
	}
	ids := map[uuid.UUID]bool{got.Entities[0].ID: true, got.Entities[1].ID: true}
	linked := false
	for _, e := range got.Entities {
		for _, c := range e.Components {
			if c.Name == "world.parent" {
				var refs []uuid.UUID
				refs = world.AppendUUIDs(refs, c.Fields[0].Value)
				linked = len(refs) == 1 && ids[refs[0]]
			}
		}
	}
	if !linked {
		t.Fatal("the copy's parent link was not remapped")
	}
	// An untracked preset is copied without a sidecar.
	if err := root.WriteFile("assets/hud.screen", []byte(`Text { }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if hud, err := Duplicate(t.Context(), root, Item{Path: "assets/hud.screen"}, nil); err != nil || hud.Path != "assets/hud copy.screen" {
		t.Fatal(hud, err)
	}
	if _, err := root.Stat("assets/hud copy.screen.meta"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestTrashAndRestore(t *testing.T) {
	root := newProject(t)
	tex, err := ImportFile(t.Context(), root, "assets", filepath.Join("testdata", "import", "checker.png"))
	if err != nil {
		t.Fatal(err)
	}
	mat, err := Import(t.Context(), root, "assets/coat.material", fmt.Appendf(nil, `{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, tex.ID))
	if err != nil {
		t.Fatal(err)
	}
	index, err := Inspect(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Trash(t.Context(), root, tex, index); err == nil || !strings.Contains(err.Error(), "used by assets/coat.material") {
		t.Fatal("trashed a texture in use", err)
	}
	if _, err := root.Stat(tex.Path); err != nil {
		t.Fatal(err)
	}
	gone, err := Trash(t.Context(), root, mat, index)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(mat.Path); !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(gone.Path, ".trash-") {
		t.Fatal(gone, err)
	}
	if list, err := List(root); err != nil || len(list) != 1 {
		t.Fatal("the trash is listed", list, err)
	}
	// Now the texture is free to go too.
	index, err = Inspect(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Trash(t.Context(), root, tex, index); err != nil {
		t.Fatal(err)
	}
	// A taken name blocks the undo, which then changes nothing.
	if err := root.WriteFile(mat.Path, []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(root, gone); err == nil {
		t.Fatal("restored over another file")
	}
	if err := root.Remove(mat.Path); err != nil {
		t.Fatal(err)
	}
	back, err := Restore(root, gone)
	if err != nil || back != mat {
		t.Fatal(back, err)
	}
	if list, err := List(root); err != nil || len(list) != 1 || list[0] != mat {
		t.Fatal(list, err)
	}
	if _, err := root.Stat(filepath.Dir(gone.Path)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the emptied trash folder stayed", err)
	}
	// An untracked file goes and comes back alone.
	if err := root.WriteFile("assets/hud.screen", []byte(`Text { }`), 0o644); err != nil {
		t.Fatal(err)
	}
	index, err = Inspect(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	hud, err := Trash(t.Context(), root, Item{Path: "assets/hud.screen"}, index)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(root, hud); err != nil {
		t.Fatal(err)
	}
	if b, err := root.ReadFile("assets/hud.screen"); err != nil || string(b) != `Text { }` {
		t.Fatal(err)
	}
	if _, err := Restore(root, Trashed{Item: mat, Path: "assets/coat.material"}); err == nil {
		t.Fatal("restored from outside the trash")
	}
}
