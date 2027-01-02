// Command lantern is a small complete game: a keeper with a lantern catches
// fireflies in dark rooms and hides from the shades. It has a title screen,
// six levels, saved progress and best times, sound, and plays with a keyboard
// or a controller.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/saves"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/window"
)

func main() {
	// The window's loop needs the main OS thread; macOS requires it.
	runtime.LockOSThread()
	level := flag.Int("level", 0, "start at this level, from 1, instead of the title")
	mute := flag.Bool("mute", false, "start without sound")
	dir := flag.String("saves-dir", "", "keep the progress in this folder instead of the player's")
	seconds := flag.Float64("seconds", 0, "quit after this many seconds (0: play on)")
	agents := flag.String("agent", "", "let an agent play: folder for its socket and token (needs a build with -tags agentapi)")
	blind := flag.Bool("no-window", false, "with -agent: run without a window")
	flag.Parse()
	limit := time.Duration(*seconds * float64(time.Second))
	play := func() error { return run(*level, *mute, *dir, *agents, limit) }
	if *agents != "" {
		play = func() error {
			// An agent starts like a new player, and leaves the progress of
			// the person at this computer alone.
			if *dir == "" {
				own, err := os.MkdirTemp("", "lantern")
				if err != nil {
					return err
				}
				defer os.RemoveAll(own)
				*dir = own
			}
			if *blind {
				return runBlind(*level, *dir, *agents, limit)
			}
			return run(*level, *mute, *dir, *agents, limit)
		}
	}
	if err := play(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// prepare makes app start at a level, 0 for the title, and quit after limit,
// 0 for never.
func prepare(app *core.App, g *game, level int, limit time.Duration) error {
	if level < 0 || level > len(rules.Levels()) {
		return fmt.Errorf("there is no level %d", level)
	}
	g.quit = app.RequestQuit
	if level > 0 {
		if err := g.begin(level - 1); err != nil {
			return err
		}
	}
	if limit > 0 {
		time.AfterFunc(limit, app.RequestQuit)
	}
	return nil
}

// runBlind runs the game without a window. Time passes only while the agent
// plays.
func runBlind(level int, dir, agents string, limit time.Duration) error {
	g, err := newGame()
	if err != nil {
		return err
	}
	p, err := attach.New(attach.Config{Dir: agents, Plays: playsDir, Logger: slog.Default()})
	if err != nil {
		return err
	}
	app := core.NewApp(saves.NewPlugin(saveConfig(dir)), g, p)
	if err := prepare(app, g, level, limit); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return attach.Drive(ctx, app, p)
}

func run(level int, mute bool, dir, agents string, limit time.Duration) error {
	g, err := newGame()
	if err != nil {
		return err
	}
	g.quiet = mute
	win := window.NewPlugin(window.Config{Title: "Lantern", Width: 1280, Height: 720})
	plugins := []core.Plugin{win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{}),
		saves.NewPlugin(saveConfig(dir)), g, &view{game: g, win: win}, &sounds{game: g, device: speakers()}}
	if agents != "" {
		p, err := attach.New(attach.Config{Dir: agents, Window: true, Plays: playsDir, Logger: slog.Default()})
		if err != nil {
			return err
		}
		plugins = append(plugins, p)
	}
	app := core.NewApp(plugins...)
	if err := prepare(app, g, level, limit); err != nil {
		return err
	}
	err = win.Drive(context.Background(), app)
	if limit > 0 {
		fmt.Printf("%d frames in %v\n", win.Stats().Images, limit)
	}
	return err
}
