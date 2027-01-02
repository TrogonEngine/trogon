package project_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func tree(t *testing.T, root string) (names []string) {
	t.Helper()
	must(t, filepath.WalkDir(root, func(name string, _ fs.DirEntry, err error) error {
		names = append(names, name)
		return err
	}))
	return names
}

// A game reads the scene as saved: with unsaved edits in an editor, in a
// folder that can only be read, and without leaving a trace.
func TestReadSaved(t *testing.T) {
	app, root, guid := fixture(t)
	prefab, marker := assets.NewGUID(), uuid.New()
	meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: prefab, Importer: "prefab"}).Marshal()
	must(t, err)
	must(t, os.WriteFile(filepath.Join(root, "p.prefab.meta"), meta, 0600))
	must(t, os.WriteFile(filepath.Join(root, "p.prefab"), []byte(`{"schema_version":1,"entities":[{"id":"`+marker.String()+`","components":{"world.transform":{"position":[0,3,0]}}}]}`), 0600))
	body := []byte(`{"schema_version":1,"entities":[{"id":"` + entity + `","components":{"world.transform":{"position":[1,0,0]},"world.editor_info":{"locked":true}}}],"instances":[{"id":"` + uuid.New().String() + `","prefab":"` + prefab.String() + `"}]}`)
	must(t, os.WriteFile(filepath.Join(root, "test.scene"), body, 0600))
	clean := tree(t, root)

	snapshot := func(w *core.World, err error) []byte {
		t.Helper()
		must(t, err)
		st, _ := world.StoreOf(w)
		data := world.AppendWorld(nil, st, core.ScenePersist|core.SnapshotPersist)
		must(t, app.DestroyWorld(w))
		return data
	}
	read := func() []byte {
		t.Helper()
		s, err := project.ReadSaved(app, root, "test.scene")
		must(t, err)
		if s.GUID != guid {
			t.Fatal(s.GUID)
		}
		return snapshot(s.Play(app))
	}
	saved := read()
	for _, name := range clean {
		if info, err := os.Stat(name); err == nil && info.IsDir() {
			must(t, os.Chmod(name, 0500))
			t.Cleanup(func() { _ = os.Chmod(name, 0700) })
		}
	}
	if !bytes.Equal(read(), saved) {
		t.Fatal("another scene in a folder that can only be read")
	}
	if now := tree(t, root); len(now) != len(clean) {
		t.Fatal("reading leaves files: ", now)
	}
	must(t, os.Chmod(root, 0700))

	// Studio has its own app. The game must not see its unsaved edit.
	studio := core.NewApp(store.NewPlugin())
	must(t, studio.Start())
	defer studio.Shutdown()
	s, err := project.Open(studio, root, "test.scene", document.Recovery{})
	must(t, err)
	w, err := s.Play()
	must(t, err)
	st, _ := world.StoreOf(w)
	if !bytes.Equal(saved, world.AppendWorld(nil, st, core.ScenePersist|core.SnapshotPersist)) {
		t.Fatal("not the world of Scene.Play")
	}
	must(t, s.Document.Edit("move", core.SetField(uuid.MustParse(entity), world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 0, 0}))))
	if !bytes.Equal(read(), saved) {
		t.Fatal("an unsaved edit changes the game")
	}
	must(t, s.Document.Close())

	must(t, os.Remove(filepath.Join(root, "p.prefab")))
	if _, err := project.ReadSaved(app, root, "test.scene"); err == nil || len(app.Worlds()) != 0 {
		t.Fatal("a scene without its prefab: ", err, len(app.Worlds()))
	}
}
