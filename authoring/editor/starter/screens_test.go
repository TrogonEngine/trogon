package starter

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

// The buttons of the menu template open a screen, start the game, go to
// another scene and quit.
func TestMenuTemplate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "menu"); err != nil {
		t.Fatal(err)
	}
	if err := project.CreateScene(root, "scenes/level2.scene"); err != nil {
		t.Fatal(err)
	}
	pause := "Column {\n    Button { id: next; text: \"Next\"; action: scene.level2 }\n    Button { id: quit; text: \"Quit\"; action: game.quit }\n}\n"
	if err := os.WriteFile(filepath.Join(root, "screens/pause.screen"), []byte(pause), 0o644); err != nil {
		t.Fatal(err)
	}
	leaveOpen(t, root, project.FirstScene, "scenes/level2.scene")
	src, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &game{root: root, scene: project.FirstScene, first: project.FirstScene, startup: "screens/menu.screen"}
	a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), g)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	if g.startupScreen(1280, 720) == nil {
		t.Fatal("missing startup menu")
	}
	step := func() {
		t.Helper()
		for range 3 {
			if err := a.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
			g.ui.Image()
		}
	}
	key := func(k platform.Key) {
		t.Helper()
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			a.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: k})
			step()
		}
	}
	step()
	if g.ui.Top() != "menu" || !g.covered() {
		t.Fatal(g.ui.Top())
	}
	g.ui.Focus("options")
	key(platform.KeyEnter)
	if g.ui.Top() != "options" {
		t.Fatal(g.ui.Top())
	}
	restore, err := g.mark()
	if err != nil {
		t.Fatal(err)
	}
	key(platform.KeyEscape)
	g.ui.Focus("start")
	was := g.world
	key(platform.KeyEnter)
	if g.covered() || g.world == was || g.world == nil {
		t.Fatal("the game did not start: ", g.ui.Top())
	}
	key(platform.KeyEscape)
	g.ui.Focus("next")
	key(platform.KeyEnter)
	if g.covered() || g.scene != "scenes/level2.scene" || len(a.Worlds()) != 1 {
		t.Fatal(g.scene, len(a.Worlds()))
	}
	for range 2 {
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if g.scene != project.FirstScene || g.ui.Top() != "options" || len(a.Worlds()) != 1 {
			t.Fatal(g.scene, g.ui.Top())
		}
		key(platform.KeyEscape)
		if g.ui.Top() != "menu" || g.ui.Focused() != "options" {
			t.Fatal(g.ui.Top(), g.ui.Focused())
		}
	}
}

// leaveOpen puts unsaved edits into the journals of scenes, as Studio does,
// and then makes the project a folder that can only be read, as an installed
// game is. The game must start all the same.
func leaveOpen(t *testing.T, root string, scenes ...string) {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, physics.NewPlugin())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown()
	for _, name := range scenes {
		s, err := project.Open(a, root, name, document.Recovery{})
		if err != nil {
			t.Fatal(err)
		}
		st, _ := world.StoreOf(s.Document.World())
		if err := s.Document.Edit("rename", core.SetField(st.ID(st.At(0)), world.NameComponentID, 1, core.TextValue(core.MustText("unsaved")))); err != nil {
			t.Fatal(err)
		}
		if err := s.Document.Close(); err != nil {
			t.Fatal(err)
		}
	}
	err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		t.Cleanup(func() { _ = os.Chmod(name, 0o755) })
		return os.Chmod(name, 0o555)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Every press reaches the screens once, however many ticks a frame has.
func TestScreensGetEachPressOnce(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "menu"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "screens/pause.screen"), []byte("Button { id: next; text: \"Next\"; action: game.resume }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, hz := range []int{20, 30, 60, 144, 240} {
		src, err := openFiles(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		g := &game{root: root, scene: project.FirstScene, first: project.FirstScene}
		a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), g)
		if err := a.Start(); err != nil {
			t.Fatal(err)
		}
		g.ui.Resize(1280, 720)
		for i := range 12 {
			before := g.ui.Top()
			for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
				a.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: platform.KeyEscape})
				for range hz / 10 {
					if err := a.Frame(time.Second / time.Duration(hz)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if g.ui.Top() == before {
				t.Errorf("%d Hz: press %d changed nothing", hz, i)
			}
		}
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	}
}
