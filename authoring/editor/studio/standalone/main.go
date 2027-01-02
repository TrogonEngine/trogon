// Package standalone runs the Studio command with its normal project,
// diagnostics, recovery, settings and lifecycle support.
package standalone

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/atspi"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/internal/studioupdate"
	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/studioext"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/diagnostics"
	"golang.org/x/mod/semver"
)

// Main is the entry point for both Studio and hosts built by studioext.
// Call once from main. Plugins are linked into the executable by its author.
func Main(sources []studioext.Source, factories ...func() core.Plugin) {
	runtime.LockOSThread()
	if err := run(sources, factories); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errOpening) {
			os.Exit(failedToOpen)
		}
		os.Exit(1)
	}
}

func run(sources []studioext.Source, factories []func() core.Plugin) error {
	if len(sources) != len(factories) {
		return errors.New("plugin list does not match Studio build")
	}
	if err := studioext.Check(sources); err != nil {
		return err
	}
	info, _ := debug.ReadBuildInfo()
	version, installed := "(devel)", false
	if info != nil && semver.IsValid(info.Main.Version) {
		version = info.Main.Version
		installed = info.Main.Sum != ""
	}
	path, pathErr := studio.SettingsPath()
	prefs, readErr := studio.ReadSettings(path)
	if err := errors.Join(pathErr, readErr); err != nil {
		fmt.Fprintln(os.Stderr, "Studio settings:", err)
	}
	fallback := len(os.Args) > 1 && os.Args[1] == fallbackArg
	if fallback {
		os.Args[1] = resumeArg
		installed = false
	}
	access := flag.Bool("atspi", false, "publish Studio controls to Linux screen readers over AT-SPI")
	actions := flag.Bool("atspi-actions", false, "allow Linux accessibility bus clients to activate visible Studio controls (enables -atspi)")
	check := flag.Bool("check-update", false, "check for a newer Studio release and exit")
	update := flag.Bool("update", false, "prepare the latest compatible Studio release and exit")
	configReport := flag.Bool("config-report", false, "print resolved renderer and audio settings as JSON without opening Studio")
	target := flag.String("target", "", "target OS for -config-report (defaults to host)")
	var playerFlags launch.PlayerFlags
	playerFlags.Register(flag.CommandLine)
	assetLinks := flag.Bool("asset-links", false, "report project dependencies, consumers, orphans and broken links as JSON")
	moveAsset := flag.String("move-asset", "", "preview a move from this project path to the final argument")
	confirmMove := flag.String("confirm-move", "", "commit only the matching move preview token")
	reimport := flag.String("reimport-material", "", "replace a tracked material relative to assets, with a source file as the last argument")
	report := flag.Bool("extension-report", false, "list linked Go extension sources as JSON and exit")
	showVersion := flag.Bool("version", false, "print the Studio version and exit")
	resume, err := readResume()
	if err != nil {
		return err
	}
	cfg := studio.Config{Resume: resume, Settings: &prefs}
	profile := diagnostics.Config{MeasureSystems: true, HangLimit: -1, HitchThreshold: -1}
	runtimeplay.ProfileFlags(flag.CommandLine, &profile)
	diagnose := flag.Bool("diagnose", true, "include engine frame diagnostics in the Studio profiler")
	flag.Uint64Var(&cfg.PreviewMaxMemoryBytes, "preview-memory", 0, "Linux address space ceiling in bytes per preview process (0 inherits limits)")
	flag.StringVar(&cfg.Preview, "preview", "", "trusted Go main package directory to build and watch during scene Play")
	flag.StringVar(&cfg.TrainPGO, "train-pgo", "", "record each Go preview's gameplay CPU profile in this directory")
	flag.StringVar(&cfg.GamePGO, "game-pgo", "", "CPU profile file for Go preview and game builds")
	flag.StringVar(&cfg.LiveFunctions, "preview-functions", "", "trusted Go source directory for individually reloadable gameplay functions")
	if pathErr == nil {
		cfg.UserSettingsDir = filepath.Dir(path)
	}
	flag.StringVar(&cfg.Project, "project", "examples/minimal", "project directory")
	flag.StringVar(&cfg.Profile, "profile", "", "named project configuration to open and edit")
	flag.StringVar(&cfg.Scenes, "scene", "scenes/marker.scene", "scenes relative to project, separated by commas")
	flag.StringVar(&cfg.Screen, "screen", "screens/hud.screen", "screen file relative to project, such as ui/settings.screen, created when saved; empty for none")
	flag.StringVar(&cfg.Character, "character", "", "character preset relative to project, such as guide.character; empty for none")
	flag.BoolVar(&cfg.Recover, "recover", false, "reopen the last session and replay unsaved edits from the project journals")
	codeDir := flag.String("code", "", "build and watch a trusted Go package exporting Scene() *code.Scene")
	var testing playtestFlags
	testing.register(flag.CommandLine)
	flag.Parse()
	if *report {
		if flag.NArg() != 0 || flag.NFlag() != 1 || resume != nil {
			return errors.New("usage: studio -extension-report")
		}
		return json.NewEncoder(os.Stdout).Encode(append([]studioext.Source{}, sources...))
	}
	if testing.specified(flag.CommandLine) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return testing.run(ctx, os.Stdout, cfg, flag.CommandLine)
	}
	if *codeDir != "" {
		if flag.NFlag() != 1 || flag.NArg() != 0 || resume != nil {
			return fmt.Errorf("usage: studio -code DIR")
		}
		return studio.WatchCode(context.Background(), *codeDir)
	}
	if *configReport {
		if *check || *update || *showVersion || resume != nil || *reimport != "" || *assetLinks || *moveAsset != "" || *confirmMove != "" || flag.NArg() != 0 {
			return fmt.Errorf("usage: studio -project DIR -config-report [-profile NAME] [-target OS] [-device-profiles FILE [-detect-device | -device-kind KIND -vram-mib N]] [-set page/field=value]")
		}
		if *target == "" {
			*target = runtime.GOOS
		}
		f, err := project.ReadProfile(cfg.Project, cfg.Profile)
		if err != nil {
			return err
		}
		_, report, err := playerFlags.Resolve(f.Values, *target)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	if *target != "" || playerFlags.Specified() {
		return fmt.Errorf("-target, -set and device flags require -config-report")
	}
	if *assetLinks || *moveAsset != "" || *confirmMove != "" {
		if *check || *update || *showVersion || resume != nil || *reimport != "" || (*assetLinks && (*moveAsset != "" || *confirmMove != "" || flag.NArg() != 0)) || (!*assetLinks && (*moveAsset == "" || flag.NArg() != 1)) {
			return fmt.Errorf("usage: studio -project DIR -asset-links or -move-asset FROM [-confirm-move TOKEN] TO")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return assetCommand(ctx, os.Stdout, cfg.Project, *moveAsset, flag.Arg(0), *confirmMove)
	}
	if *reimport != "" {
		if *check || *update || *showVersion || resume != nil || flag.NArg() != 1 {
			return fmt.Errorf("usage: studio -project DIR -reimport-material TARGET.material SOURCE")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return reimportMaterial(ctx, cfg.Project, *reimport, flag.Arg(0))
	}
	if *check && *update {
		return fmt.Errorf("choose -check-update or -update")
	}
	cache, cacheErr := studioupdate.Cache()
	if installed && prefs.AutoUpdate && cacheErr == nil && resume == nil {
		// Forward every argument, including the project and recovery flags.
		// Only a failure to start is safe to retry in the original Studio.
		path, err := studioupdate.Ready(cache, version)
		if path != "" {
			cmd := exec.Command(path, os.Args[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err = cmd.Start(); err == nil {
				return cmd.Wait()
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "Using original Studio build:", err)
		}
	}
	if *showVersion {
		fmt.Println("Trogon Studio", version)
		return nil
	}
	if *check || *update {
		if *update && cacheErr != nil {
			return cacheErr
		}
		tag, err := prepare(context.Background(), cache, version, *update)
		if err == nil && tag != "" {
			fmt.Printf("Studio %s is ready. Reopen Studio to update.\n", tag)
		}
		return err
	}
	// Without a word about what to open, Studio asks. The window still needs
	// a project to stand on, so it gets an empty one that goes away again.
	cleanUp := func() {}
	if asksForProject(flag.CommandLine, resume != nil) {
		done, err := startPage(&cfg)
		if err != nil {
			return err
		}
		cleanUp = done
		defer done()
	}
	if err := loadProject(&cfg); err != nil {
		return err
	}
	for i, newPlugin := range factories {
		plugin, err := constructPlugin(sources[i].Module, newPlugin)
		if err != nil {
			if resume != nil {
				return errors.Join(errOpening, err)
			}
			return err
		}
		cfg.OptionalPlugins = append(cfg.OptionalPlugins, plugin)
	}
	bg := services{path: path, project: cfg.Project, cache: cache, version: version, installed: installed && cacheErr == nil}
	feeds := bg.configure(prefs)
	cfg.UpdateReady, cfg.Live, cfg.ApplySettings = feeds.Ready, feeds.Live, bg.save
	h := handoff{cache: cache, current: version}
	if cacheErr == nil && !cfg.StartPage {
		dir := filepath.Join(cache, "extensions")
		cfg.Extensions = &studio.ExtensionHost{Cache: dir, Sources: sources, Prepare: func(build studioext.Installation, state studio.Resume) error {
			path, err := build.Executable(dir)
			if err != nil {
				return err
			}
			return h.start(path, state)
		}}
	}
	if bg.installed && !cfg.StartPage {
		cfg.PrepareRestart = h.prepare
	}
	var chosen string
	cfg.OpenProject = func(dir string) { chosen = dir }
	stopAccess := func() {}
	if *actions {
		cfg.AccessibilityActions = new(studio.AccessibilityActions)
	}
	if *access || *actions {
		stopAccess = atspi.Start(&cfg)
	}
	if *diagnose || profile.ProfileDir != "" || runtimeplay.RequestedExactAllocs(flag.CommandLine) {
		cfg.Plugins = append(cfg.Plugins, diagnostics.NewPlugin(profile))
	}
	err = studio.Run(context.Background(), cfg)
	stopAccess()
	bg.stop()
	bg.workers.Wait()
	if err != nil && resume != nil && !resume.Opened {
		err = errors.Join(errOpening, err)
	}
	if err == nil && chosen != "" {
		cleanUp()
		return openProject(chosen, flag.CommandLine)
	}
	return h.finish(err)
}

func prepare(ctx context.Context, cache, version string, install bool) (string, error) {
	if !semver.IsValid(version) {
		return "", fmt.Errorf("this development build has no version to compare. Use the installed Studio")
	}
	tag, err := studioupdate.Latest(ctx, version)
	if err != nil {
		return "", err
	}
	if tag == version {
		fmt.Println("Studio is up to date at", version)
		return "", nil
	}
	if !install {
		fmt.Printf("Studio %s is available (running %s)\n", tag, version)
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := studioupdate.Stage(ctx, cache, version, tag); err != nil {
		return "", err
	}
	return tag, nil
}
