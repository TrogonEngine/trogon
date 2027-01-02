package project_test

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type liftTypes struct {
	core.BasePlugin
	manual bool
}

func (liftTypes) ID() string                  { return "test.lift" }
func (liftTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (p liftTypes) Build(a *core.App) error {
	if p.manual {
		if err := gameplay.Register(a); err != nil {
			return err
		}
	}
	return world.Register(a, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()),
		world.Define[gfx.SceneLight](gfx.DefaultSceneLight()), world.Define[gfx.Camera](gfx.DefaultCamera()), world.Define[gfx.Sun](gfx.DefaultSun()))
}

func TestScriptedLiftInPreviewAndSavedGame(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	must(t, project.CreateFrom(root, "Lift", "lift"))
	studio := core.NewApp(store.NewPlugin(), liftTypes{manual: true})
	game := core.NewApp(store.NewPlugin(), liftTypes{}, gameplay.Plugin{Before: []string{scripting.UpdateSystem}}, scripting.NewPlugin())
	for _, app := range []*core.App{studio, game} {
		must(t, app.Start())
		t.Cleanup(func() { must(t, app.Shutdown()) })
	}
	scene, err := project.Open(studio, root, project.FirstScene, document.Recovery{})
	must(t, err)
	t.Cleanup(func() { must(t, scene.Document.Close()) })
	preview, err := scene.StartPreview(nil)
	must(t, err)
	t.Cleanup(func() { must(t, preview.Stop()) })
	saved, err := project.ReadSaved(game, root, project.FirstScene)
	must(t, err)
	// A game can prepare a whole new scene before closing the old one.
	// A subsequent change to disk cannot alter an already prepared scene.
	must(t, os.WriteFile(filepath.Join(root, "scripts", "lift.tmod"), []byte("func update(){x=}"), 0600))
	if _, err = project.ReadSaved(game, root, project.FirstScene); err == nil || !strings.Contains(err.Error(), "scripts/lift.tmod") || len(game.Worlds()) != 0 {
		t.Fatal("invalid source or leaked world", err)
	}
	w, err := saved.Play(game)
	must(t, err)
	st, _ := world.StoreOf(w)
	ed, _ := world.StoreOf(scene.Document.World())
	var lift, cargo uuid.UUID
	for i := range st.Len() {
		h := st.At(i)
		n, ok := st.Get(h, world.NameComponentID).(*world.Name)
		if !ok {
			continue
		}
		switch n.Text.String() {
		case "Lift":
			lift = st.ID(h)
		case "Cargo A":
			cargo = st.ID(h)
		}
	}
	height := func(st world.Store, id uuid.UUID) float32 {
		t.Helper()
		h, ok := st.Lookup(id)
		if !ok {
			t.Fatal("missing entity", id)
		}
		pose, ok := world.WorldTransform(st, h)
		if !ok {
			t.Fatal("missing pose", id)
		}
		return pose.Position[1]
	}
	before := height(ed, lift)
	driver := core.ManualDriver{}
	for tick := 1; tick <= 120; tick++ {
		must(t, preview.Step())
		must(t, preview.ScriptFault)
		must(t, driver.Step(game))
		must(t, w.MustResource[*scripting.Bindings]().Fault(lift))
		for _, id := range []uuid.UUID{lift, cargo} {
			if a, b := height(st, id), height(preview.Store(), id); a != b {
				t.Fatalf("tick %d: game at %v, preview at %v", tick, a, b)
			}
		}
		if tick%30 == 0 {
			want := before + []float32{.5, 1, .5, 0}[tick/30-1]
			if got := height(st, lift); math.Abs(float64(got-want)) > 1e-6 {
				t.Fatalf("tick %d: lift at %v, want %v", tick, got, want)
			}
		}
	}
	must(t, preview.Stop())
	if scene.Document.Dirty() || height(ed, lift) != before {
		t.Fatal("preview changed the scene")
	}
	must(t, game.DestroyWorld(w))
}

func TestEntityScriptFiles(t *testing.T) {
	root := t.TempDir()
	file, err := project.CreateEntityScript(root, "lift.tmod")
	must(t, err)
	if file != "scripts/lift.tmod" {
		t.Fatal(file)
	}
	for _, bad := range []string{"", "../lift", "dir/../lift", "/tmp/lift", "lift", "dir/file", "a\\b", "a:b", ".hidden", strings.Repeat("a", 257)} {
		if _, err := project.CreateEntityScript(root, bad); err == nil {
			t.Fatalf("created %q", bad)
		}
	}
	for _, bad := range []string{"lift.tmod", "scripts/../lift.tmod", "tools/lift.tmod", "scripts/other.go", "scripts/x/lift.tmod"} {
		if _, err := project.ReadEntityScript(root, bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	_, err = project.ReadEntityScript(root, file)
	must(t, err)
	files, err := project.EntityScripts(root)
	must(t, err)
	if !slices.Equal(files, []string{file}) {
		t.Fatal(files)
	}
	must(t, os.WriteFile(filepath.Join(root, file), []byte(strings.Repeat(" ", scripting.MaxBytes+1)), 0600))
	if _, err := project.ReadEntityScript(root, file); err == nil || !strings.Contains(err.Error(), "16 KiB") {
		t.Fatal(err)
	}
}

func TestScriptSymlinkIsNotAProjectFile(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	_, err := project.CreateEntityScript(other, "lift")
	must(t, err)
	if err = os.Symlink(filepath.Join(other, "scripts"), filepath.Join(root, "scripts")); err != nil {
		t.Skip(err)
	}
	if _, err := project.CreateEntityScript(root, "other"); err == nil {
		t.Fatal("followed linked folder")
	}
	if _, err := project.ReadEntityScript(root, "scripts/lift.tmod"); err == nil {
		t.Fatal("read outside project")
	}
}
