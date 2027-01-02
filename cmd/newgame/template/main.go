// The game's window: it draws the world and passes the keys on. The rules
// are in package game.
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

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/cmd/newgame/template/game"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/mods/manager"
	modmenu "github.com/trogonengine/trogon/content/mods/menu"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/saves"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/loading"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/simulation/physics"
)

func init() { runtime.LockOSThread() } // the window belongs to the main thread

func optionsFor(dir string) manager.Options {
	o := game.ModOptions(dir)
	o.OpenPack = assets.OpenModPack
	return o
}

func main() {
	follow := flag.Bool("follow", false, "use a closer camera that follows the player")
	seed := flag.Uint64("loot-seed", 0, "seed for chest contents and enemy drops (keep the same value when resuming)")
	slot := flag.String("save", "", "continue this save, such as river, and update it on exit (auto: the last autosave)")
	backup := flag.Bool("backup", false, "with -save: continue from the save before the last one")
	savesDir := flag.String("saves-dir", "", "folder of the saves (default: the player's folder for this game)")
	seconds := flag.Float64("seconds", 0, "quit after this many seconds (0: run until closed)")
	dir := flag.String("mods-dir", "", "mod folder (default: mods beside the executable)")
	menu := flag.Bool("mod-menu", false, "open the F1 mod menu on launch")
	agents := flag.String("agent", "", "let an agent play: folder for its socket and token (needs a build with -tags agentapi)")
	blind := flag.Bool("no-window", false, "with -agent: run without a window")
	noMods := flag.Bool("no-mods", runtime.GOOS == "js" || runtime.GOOS == "ios" || runtime.GOOS == "android", "ignore all mods for this launch")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [flags] [saves | mods [list|verify|install|enable|enable-tree|disable|order|reset|schema|records|refs|conflicts|profile|fingerprint|lock|check|sync|patch|bundle|unpack%s]]\n", os.Args[0], extraCommands)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 1 && flag.Arg(0) == "saves" {
		if err := listSaves(*savesDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() > 0 {
		if flag.Arg(0) != "mods" || *noMods {
			flag.Usage()
			os.Exit(2)
		}
		options := optionsFor(*dir)
		if err := runModCommand(options, os.Stdout, flag.Args()[1:]...); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	g := &game.Game{SaveSlot: *slot, LoadBackup: *backup, LootSeed: *seed}
	if *agents != "" && *blind {
		if err := runBlind(g, *agents, *dir, *savesDir, *noMods); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(g, time.Duration(*seconds*float64(time.Second)), *dir, *savesDir, *noMods, *menu, *follow, *agents); err != nil {
		slog.Error("the game stopped", "error", err)
		_ = window.ShowError("My game", err.Error())
		os.Exit(1)
	}
}

// listSaves prints the slots, the newest first.
func listSaves(dir string) error {
	store, err := saves.Open(game.SaveConfig(dir))
	if err != nil {
		return err
	}
	defer store.Close()
	list, err := store.List()
	for _, s := range list {
		if s.Err != nil {
			fmt.Printf("%-16s %v\n", s.Slot, s.Err)
			continue
		}
		fmt.Printf("%-16s %s  %s  %s\n", s.Slot, s.Saved.Local().Format(time.DateTime), s.Played.Round(time.Second), s.Name)
	}
	return err
}

func run(g *game.Game, limit time.Duration, dir, savesDir string, noMods, showMenu, follow bool, agents string) error {
	meshes := assets.NewMemSource()
	for _, b := range append(shapes.Assets(), looks()...) {
		if err := meshes.Put(b); err != nil {
			return err
		}
	}
	title := "My game"
	if !noMods {
		title += "   |   F1  Mods"
	}
	windowConfig := window.Config{Title: title, Width: 1280, Height: 720}
	renderConfig := render.Config{}
	if runtime.GOOS == "js" {
		windowConfig.Width, windowConfig.Height = 800, 450
		windowConfig.PreferCanvasFormat = true
		renderConfig = render.Config{DisableRayTracing: true, AntiAliasing: render.AAFXAA, ShadowSize: 512, Cascades: 2, ResolutionScale: .75, FramesInFlight: 1}
	}
	win := window.NewPlugin(windowConfig)
	plugins := []core.Plugin{
		win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(renderConfig),
		store.NewPlugin(), assets.NewPlugin(assets.Config{Source: meshes, DisableMods: noMods}),
		physics.NewPlugin(), scenerender.NewPlugin(scenerender.Config{Surface: true, World: game.WorldName}),
		g, &view{game: g, follow: follow},
	}
	bar := &loading.Bar{}
	if reports := gameReports(); reports != nil {
		plugins = append(plugins, reports)
		defer reports.ReportPanic()
	}
	plugins = append(plugins, loading.NewPlugin(loading.Config{Show: func(s loading.Status) error {
		w, h := win.FramebufferSize()
		return win.DrawOverlay(bar.Image(w, h, s.Fraction))
	}}))
	if g.SaveSlot != "" {
		plugins = append(plugins, saves.NewPlugin(game.SaveConfig(savesDir)))
	}
	if !noMods {
		options := optionsFor(dir)
		menu := modmenu.New(win, options)
		menu.Visible = showMenu
		plugins = append(plugins, modruntime.NewPlugin(options), menu)
	}
	if agents != "" {
		p, err := attach.New(attach.Config{Dir: agents, Window: true, Plays: game.Plays, Logger: slog.Default()})
		if err != nil {
			return err
		}
		plugins = append(plugins, p)
	}
	app := core.NewApp(plugins...)
	if err := trogon.ParallelSystems(app, 0); err != nil {
		return err
	}
	if limit > 0 {
		time.AfterFunc(limit, app.RequestQuit)
	}
	return win.Drive(context.Background(), app)
}

// runBlind runs the rules alone. Time passes only while the agent plays.
func runBlind(g *game.Game, agents, dir, savesDir string, noMods bool) error {
	p, err := attach.New(attach.Config{Dir: agents, Plays: game.Plays, Logger: slog.Default()})
	if err != nil {
		return err
	}
	plugins := []core.Plugin{g, p}
	if g.SaveSlot != "" {
		plugins = append(plugins, saves.NewPlugin(game.SaveConfig(savesDir)))
	}
	if !noMods {
		plugins = append(plugins, modruntime.NewPlugin(optionsFor(dir)))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return attach.Drive(ctx, trogon.NewSimulation(plugins...), p)
}
