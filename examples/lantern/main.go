// Command lantern is a small complete game: a keeper with a lantern catches
// fireflies in dark rooms and hides from the shades. It has a title screen,
// six levels, saved progress and best times, sound, and plays with a keyboard
// or a controller.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/saves"
	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/wgpu"
	"github.com/trogonengine/trogon/render/window"
)

func main() {
	// The window's loop needs the main OS thread; macOS requires it.
	runtime.LockOSThread()
	level := flag.Int("level", 0, "start at this level, from 1, instead of the title")
	mute := flag.Bool("mute", false, "start without sound")
	dir := flag.String("saves-dir", "", "keep the progress in this folder instead of the player's")
	seconds := flag.Float64("seconds", 0, "quit after this many seconds (0: play on)")
	flag.Parse()
	if err := run(*level, *mute, *dir, time.Duration(*seconds*float64(time.Second))); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(level int, mute bool, dir string, limit time.Duration) error {
	if level < 0 || level > len(rules.Levels()) {
		return fmt.Errorf("there is no level %d", level)
	}
	g, err := newGame()
	if err != nil {
		return err
	}
	g.quiet = mute
	win := window.New(window.Config{Title: "Lantern", Width: 1280, Height: 720})
	app := core.NewApp(win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{}),
		saves.NewPlugin(saveConfig(dir)), g, &view{game: g, win: win}, &sounds{game: g, device: speakers()})
	g.quit = app.RequestQuit
	if level > 0 {
		if err := g.begin(level - 1); err != nil {
			return err
		}
	}
	if limit > 0 {
		time.AfterFunc(limit, app.RequestQuit)
	}
	err = win.Drive(context.Background(), app)
	if limit > 0 {
		fmt.Printf("%d frames in %v\n", win.Stats().Images, limit)
	}
	return err
}
