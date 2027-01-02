// Example: a HUD of your own.
//
// A diver's visor, made in three ways that fit together:
//
//   - ui/*.screen: files with the layout and with shapes of your own (Shape).
//     A saved change shows at once.
//   - ui/night.style: colors of a style. A saved change shows at once.
//   - look.go and sonar.go: a style and a widget in Go, for all that files
//     cannot say. After a change "uiscreen run" builds the game again, and
//     the new one goes on where the old one was. See package hot.
//
// Run it from the root of the repository, and change any of these files:
//
//	go run ./cmd/uiscreen run ./examples/ui/hud
//
// Esc opens the menu. See README.md for how to make your own.
package main

import (
	"embed"
	"flag"
	"image/png"
	"io/fs"
	"log"
	"os"
	"time"

	_ "github.com/trogonengine/canvas/gpu" // draws on the GPU

	gogpu "github.com/trogonengine/platform"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/hot"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

//go:embed ui
var embedded embed.FS

func main() {
	folder := flag.String("ui", "examples/ui/hud/ui", "folder with the screens; without it the program has its own")
	picture := flag.String("picture", "", "write a PNG instead of opening a window")
	flag.Parse()
	if err := run(*folder, *picture); err != nil {
		log.Fatal(err)
	}
}

// files returns the folder, so that changes show, or the files in the program.
func files(folder string) fs.FS {
	if _, err := os.Stat(folder); err == nil {
		return os.DirFS(folder)
	}
	own, err := fs.Sub(embedded, "ui")
	if err != nil {
		panic(err) // the name is right
	}
	return own
}

func newUI(files fs.FS, d *dive, quit func()) (*game.UI, error) {
	library := screen.NewLibrary()
	library.Register(sonar())
	var ui *game.UI
	ui = game.New(game.Options{
		Options: screen.Options{Files: files, Library: library, Data: d.data(map[string]func(){
			"game.resume": func() { ui.CloseAll() }, "game.quit": quit,
		})},
		Style: "visor", Styles: map[string]game.Style{"visor": visor()},
		Menu: "pause", Fade: 120 * time.Millisecond,
		Watch: 200 * time.Millisecond, // leave it out of the game that you give to players
	})
	return ui, ui.Show("hud")
}

func run(folder, picture string) error {
	d := newDive()
	again := hot.Start() // nil for a player, and then it does nothing
	before := saved{Width: 1280, Height: 720}
	rebuilt := again.Load(&before) // for the size of the window
	win := gogpu.NewApp(gogpu.DefaultConfig().WithTitle("A HUD of your own").WithSize(before.Width, before.Height).
		WithNoFocus(rebuilt)) // you go on typing in your editor
	ui, err := newUI(files(folder), d, win.Quit)
	if err != nil {
		return err
	}
	v := newView(ui, d)
	if picture != "" {
		f, err := os.Create(picture)
		if err != nil {
			return err
		}
		v.ui.Step(time.Second)
		d.step(3 * time.Second)
		if err := png.Encode(f, v.frame(1280, 720)); err != nil {
			return err
		}
		return f.Close()
	}

	window := app.New(app.WithWindowProvider(win), app.WithPlatformProvider(win), app.WithEventSource(win.EventSource()))
	window.SetRoot(v)
	again.Serve(hot.Options{
		Save: func() any { w, h := win.Size(); return save(ui, d, w, h) },
		Quit: win.Quit, Wake: win.RequestRedraw,
	})
	v.begin = func() { // the window is open, and the old program goes on until now
		var s saved
		if again.Load(&s) {
			load(ui, d, s)
		}
	}
	v.end = again.Frame
	return desktop.Run(win, window)
}

// saved is what the program wants to have again after "uiscreen run" has
// built it anew. A game also saves the first three with its settings.
type saved struct {
	Style         string
	Glass         glass.Adjust
	HUD           game.HUD
	Time          time.Duration
	Menu          string
	Width, Height int
}

func save(ui *game.UI, d *dive, width, height int) saved {
	return saved{ui.Style(), ui.Glass(), ui.HUD(), d.time, ui.Top(), width, height}
}

func load(ui *game.UI, d *dive, s saved) {
	d.step(s.Time)
	for _, err := range []error{ui.SetStyle(s.Style), ui.SetGlass(s.Glass), ui.SetHUD(s.HUD)} {
		if err != nil { // such as a style that is gone
			log.Print(err)
		}
	}
	if s.Menu != "" {
		_ = ui.Open(s.Menu)
	}
	ui.Step(time.Second) // it is open already, so nothing fades in
}
