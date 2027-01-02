// Command screen-play uses a single inventory and health model in the game
// UI and Studio. Run from the editor checkout, optionally with -studio.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

const hudPath = "screens/hud.screen"

type player struct {
	hp, herbs int
	health    state.Signal[float64]
	label     state.Signal[string]
	count     state.Signal[int]
}

func newPlayer() *player {
	p := &player{hp: 50, herbs: 2, health: state.NewSignal(0.0), label: state.NewSignal(""), count: state.NewSignal(0)}
	p.publish()
	return p
}

func (p *player) publish() {
	p.health.Set(float64(p.hp) / 100)
	p.label.Set(fmt.Sprintf("%d%%", p.hp))
	p.count.Set(p.herbs)
}

func (p *player) use() {
	if p.herbs == 0 || p.hp >= 100 {
		return
	}
	p.herbs--
	p.hp = min(100, p.hp+30)
	p.publish()
}

func (p *player) bindings() screen.Data {
	return screen.Data{Values: map[string]any{
		"player.health":     p.health.AsReadonly(),
		"player.healthText": p.label.AsReadonly(),
		"player.items":      screen.Items{{"name": "Herb", "icon": "", "count": p.count.AsReadonly(), "use": p.use}},
	}, Actions: map[string]func(){"inventory.use": p.use}}
}

func play(path string) (*studio.ScreenPlay, error) {
	if path != hudPath {
		return nil, nil
	}
	return &studio.ScreenPlay{Data: newPlayer().bindings()}, nil
}

// Run the HUD as an interactive overlay. Exercise the same button through
// game input without a window or a GPU.
func run(root string, p *player) error {
	data := p.bindings()
	locales, err := uiscreen.Locales(os.DirFS(filepath.Join(root, uiscreen.LocaleDir)))
	if err != nil {
		return err
	}
	if len(locales) > 0 {
		data.Text = locales[0].Text
	}
	ui := game.New(game.Options{Options: screen.Options{Files: os.DirFS(filepath.Join(root, "screens")), Data: data}})
	if err := ui.Open("hud"); err != nil {
		return err
	}
	defer ui.CloseAll()
	if !ui.Focus("use") || !ui.Button(game.Accept, true) || !ui.Button(game.Accept, false) {
		return errors.New("the HUD did not handle Use item")
	}
	ui.Image()
	return ui.Err()
}

// Resolve packaged data independently of the launcher's working directory.
// Studio creates journals and project settings, so it needs a separate copy.
func projectRoot(executable, project string, edit bool) (string, error) {
	dir := filepath.Dir(executable)
	assets := filepath.Join(dir, "assets")
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		assets = filepath.Join(filepath.Dir(dir), "Resources", "assets")
	}
	if info, err := os.Stat(filepath.Join(assets, hudPath)); err == nil && info.Mode().IsRegular() {
		if project == "" {
			project = assets
		}
		if edit {
			target, err := os.Stat(filepath.Join(project, hudPath))
			if err == nil && os.SameFile(info, target) {
				return "", errors.New("copy the packaged assets to a writable directory and pass -studio -project <copy>")
			}
		}
	}
	if project == "" {
		project = "examples/minimal"
	}
	return project, nil
}

func start(project string, edit bool) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	root, err := projectRoot(executable, project, edit)
	if err != nil {
		return err
	}
	if edit {
		return studio.Run(context.Background(), studio.Config{Project: root, Scenes: "scenes/marker.scene", Screen: hudPath, PlayScreen: play})
	}
	p := newPlayer()
	if err := run(root, p); err != nil {
		return err
	}
	fmt.Printf("Health %d%% · Herbs left %d\n", p.hp, p.herbs)
	return nil
}

func main() {
	runtime.LockOSThread()
	project := flag.String("project", "", "directory containing "+hudPath+" (default packaged assets or examples/minimal)")
	edit := flag.Bool("studio", false, "open UI Design in Studio")
	flag.Parse()
	if err := start(*project, *edit); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
