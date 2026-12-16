// The game's window: it draws the world and passes the keys on. The rules
// are in package game.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/trogonengine/assets"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/world"
	"github.com/trogonengine/physics"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/testscene"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/render/window"
	"github.com/trogonengine/trogon/cmd/newgame/template/game"
)

func init() { runtime.LockOSThread() } // the window belongs to the main thread

func main() {
	seconds := flag.Float64("seconds", 0, "quit after this many seconds (0: run until closed)")
	flag.Parse()
	if err := run(time.Duration(*seconds * float64(time.Second))); err != nil {
		slog.Error("the game stopped", "error", err)
		_ = window.ShowError("My game", err.Error())
		os.Exit(1)
	}
}

func run(limit time.Duration) error {
	meshes := assets.NewMemSource()
	for _, b := range testscene.Assets() {
		if err := meshes.Put(b); err != nil {
			return err
		}
	}
	g := &game.Game{}
	win := window.New(window.Config{Title: "My game", Width: 1280, Height: 720})
	app := core.NewApp(
		win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{}),
		world.New(), assets.NewPlugin(assets.Config{Source: meshes}),
		physics.New(), scenerender.New(scenerender.Config{Surface: true, World: game.WorldName}),
		g, &view{game: g},
	)
	if limit > 0 {
		time.AfterFunc(limit, app.RequestQuit)
	}
	return win.Drive(context.Background(), app)
}
