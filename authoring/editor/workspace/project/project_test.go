package project_test

import (
	"bytes"
	"errors"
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

const entity = "c2bee319-23be-4199-8f17-83a345f70ae1"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (*core.App, string, assets.GUID) {
	t.Helper()
	app := core.NewApp(store.NewPlugin())
	must(t, app.Start())
	t.Cleanup(func() { must(t, app.Shutdown()) })
	root := t.TempDir()
	file := filepath.Join(root, "test.scene")
	body := []byte(`{"schema_version":1,"entities":[{"id":"` + entity + `","components":{"world.transform":{}}}]}`)
	must(t, os.WriteFile(file, body, 0600))
	id := assets.NewGUID()
	meta, err := (&bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: id, Importer: "scene"}).Marshal()
	must(t, err)
	must(t, os.WriteFile(file+".meta", meta, 0600))
	return app, root, id
}

func TestProjectRootAndPlayIsolation(t *testing.T) {
	app, root, guid := fixture(t)
	t.Chdir(filepath.Dir(root))
	scene, err := project.Open(app, filepath.Base(root), "test.scene", document.Recovery{})
	must(t, err)
	t.Chdir(t.TempDir())
	if scene.GUID != guid || !filepath.IsAbs(scene.Root) || scene.Path != "test.scene" {
		t.Fatal("unexpected source identity", scene)
	}
	id := uuid.MustParse(entity)
	doc := scene.Document
	must(t, doc.Edit("move", core.SetField(id, world.TransformComponentID, 1, core.Vec3Value([3]float32{5, 0, 0}))))
	expected, err := doc.Snapshot()
	must(t, err)
	play, err := scene.Play()
	must(t, err)
	st, _ := world.StoreOf(play)
	e, ok := st.Lookup(id)
	if !ok || play.Mode() != core.WorldPlay {
		t.Fatal("Play did not clone the edit world")
	}
	x := &st.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
	if *x != 5 {
		t.Fatal("unsaved position missing in Play")
	}
	*x = 9
	must(t, app.DestroyWorld(play))
	must(t, doc.Save())
	must(t, doc.Close())
	actual, err := os.ReadFile(filepath.Join(root, scene.Path))
	must(t, err)
	if !bytes.Equal(actual, expected) {
		t.Fatal("simulation modified the saved scene")
	}
	if _, err := scene.Play(); err == nil || len(app.Worlds()) != 0 {
		t.Fatal("closed scene started Play or leaked a world")
	}
}

func TestOpenRejectsInvalidSources(t *testing.T) {
	app, root, _ := fixture(t)
	reject := func(root, name string) {
		t.Helper()
		if _, err := project.Open(app, root, name, document.Recovery{}); err == nil || len(app.Worlds()) != 0 {
			t.Fatalf("accepted invalid %q in %q or leaked a world", name, root)
		}
	}
	reject("", "test.scene")
	for _, name := range []string{"Test.scene", "./test.scene", "other/../test.scene", "test.prefab", filepath.Join(root, "test.scene")} {
		reject(root, name)
	}
	reject(t.TempDir(), "../"+filepath.Base(root)+"/test.scene")
	file := filepath.Join(root, "test.scene.meta")
	for _, invalid := range []string{`{}`, `{"schema_version":1,"guid":"` + assets.NewGUID().String() + `","importer":"texture"}`} {
		must(t, os.WriteFile(file, []byte(invalid), 0600))
		reject(root, "test.scene")
	}
	must(t, os.Remove(file))
	reject(root, "test.scene")
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Open created a new identity")
	}
}

func TestOpenRejectsExternalSymlink(t *testing.T) {
	app, outside, _ := fixture(t)
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	if _, err := project.Open(app, root, "linked/test.scene", document.Recovery{}); err == nil {
		t.Fatal("opened an external project through a symlink")
	}
}
