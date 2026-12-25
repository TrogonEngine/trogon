package starter

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/assets"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	store "github.com/trogonengine/trogon/core/world"
	"github.com/trogonengine/trogon/editor/project"
	"github.com/trogonengine/trogon/physics"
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
	src, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &game{root: root, scene: project.FirstScene, first: project.FirstScene, startup: "screens/menu.screen"}
	a := core.NewApp(store.New(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.New(), g)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	g.ui.Resize(1280, 720)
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
}
