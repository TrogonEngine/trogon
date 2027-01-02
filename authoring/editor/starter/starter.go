// Package starter is a ready program for projects made in Studio. It opens
// the project's first scene, simulates it and draws it, in a window of its own
// or inside Studio's Play. A game can start with nothing else:
//
//	func main() { starter.Main() }
//
// and give Main plugins with rules of its own as it grows.
package starter

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/preview"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/foundation/diagnostics"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/simulation/physics"
)

func init() { runtime.LockOSThread() } // the window belongs to the main thread

// Main runs the game and ends the process when it fails. It takes the project
// from the working folder, or from beside the program in a finished build.
func Main(rules ...core.Plugin) {
	diagnose := flag.Bool("diagnose", false, "log local performance diagnoses and save hitch reports")
	var profile diagnostics.Config
	runtimeplay.ProfileFlags(flag.CommandLine, &profile)
	dir := flag.String("project", "", "folder of the project (default: here, or beside the program)")
	var saves checkpointPaths
	flag.StringVar(&saves.input, "checkpoint-in", "", "start from a standalone component checkpoint")
	var live string
	access := map[string]string{}
	if attach.Enabled {
		for _, id := range []string{"codex", "claude", "player"} {
			flag.Func("agent-"+id, "off, read, control or edit", func(v string) error { access[id] = v; return nil })
		}
		flag.StringVar(&live, "agent", "", "share this development game through a private directory for mcp-bridge -attach")
		flag.StringVar(&saves.output, "checkpoint-out", "", "persist explicit play.mark requests to a private file (requires -agent)")
	}
	flag.Parse()
	root, err := find(*dir)
	if err == nil {
		err = run(root, live, rules, access, *diagnose, profile, saves)
	}
	if err != nil {
		slog.Error("the game stopped", "error", err)
		if !inStudio() {
			_ = window.ShowError("The game stopped", err.Error())
		}
		os.Exit(1)
	}
}

// inStudio reports whether Studio's Play started this program: it names the
// scene and reads the pictures from the standard output.
func inStudio() bool { return os.Getenv("TROGON_SCENE") != "" }

func find(dir string) (string, error) {
	if dir != "" {
		return filepath.Abs(dir)
	}
	var places []string
	if here, err := os.Getwd(); err == nil {
		places = append(places, here)
	}
	if self, err := os.Executable(); err == nil {
		places = append(places, filepath.Dir(self))
	}
	for _, p := range places {
		if info, err := os.Lstat(filepath.Join(p, project.SettingsFile)); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", fmt.Errorf("no %s here or beside the program", project.SettingsFile)
}

// firstScene is where the game starts.
func firstScene(root string, s project.Settings) (string, error) {
	if name := cmp.Or(os.Getenv("TROGON_SCENE"), s.GameScene); name != "" {
		return name, nil
	}
	if len(s.Startup.Scenes) > 0 {
		return s.Startup.Scenes[0], nil
	}
	ready, _, err := project.SceneFiles(root)
	if err == nil && len(ready) == 0 {
		err = errors.New("the project has no scene")
	}
	if err != nil {
		return "", err
	}
	return ready[0], nil
}

func run(root, live string, rules []core.Plugin, access map[string]string, diagnose bool, profile diagnostics.Config, saves checkpointPaths) error {
	openedAt := time.Now()
	f, err := project.ReadSettings(root)
	if err != nil {
		return err
	}
	scene, err := firstScene(root, f.Values)
	if err != nil {
		return err
	}
	first := scene
	checkpoint, err := saves.open(live != "", inStudio())
	if err != nil {
		return err
	}
	if checkpoint != nil && checkpoint.resume != nil {
		scene = checkpoint.resume.Scene
	}
	guid, err := project.SceneGUID(root, scene)
	if err != nil {
		return err
	}
	files, err := openFiles(root)
	if err != nil {
		return err
	}
	defer files.close()
	var host attach.Plugin
	if live != "" {
		host, err = attach.New(attach.Config{Dir: live, Access: access, Window: true, Logger: slog.Default()})
		if err != nil {
			return err
		}
		rules = append(rules, host)
	}
	explicit := runtimeplay.RequestedExactAllocs(flag.CommandLine)
	diagnose = diagnose || explicit
	if diagnose || host != nil || profile.ProfileDir != "" {
		if (profile.ProfileDir != "" || explicit) && providesDiagnostics(rules) {
			return errors.New("set recording options on the game's custom diagnostics plugin")
		}
		rules = withDiagnostics(rules, f.Values.Window.MaxFPS, diagnose, profile)
	}
	g, app, err := compose(root, scene, guid, f.Values, files, inStudio(), rules)
	if err != nil {
		return err
	}
	g.diagnose = diagnose
	g.first, g.checkpoint = first, checkpoint
	if host == nil && diagnose {
		if err := app.SetTickObserver(g.timingTick); err != nil {
			return err
		}
	}
	if host != nil {
		unregister, err := attach.Register(live, "Game · "+filepath.Base(root)+" · "+scene)
		if err != nil {
			return err
		}
		defer unregister()
		if err := g.offerRuntime(app, host); err != nil {
			return err
		}
	}
	if diagnose || host != nil {
		g.probe = &startupProbe{opened: openedAt, drive: time.Now()}
	}
	if g.win == nil {
		return preview.Run(app, func(img *image.RGBA) error { return g.picture(app, img) })
	}
	return g.win.Drive(context.Background(), app)
}

// compose puts the game together with the settings of the project. Studio takes
// pictures of it; otherwise it has a window.
func compose(root, scene string, guid contract.GUID, s project.Settings, source assets.Source, studio bool, rules []core.Plugin) (*game, *core.App, error) {
	frame, graphics, err := launch.Config(s)
	if err != nil {
		return nil, nil, err
	}
	g := &game{root: root, scene: scene, first: scene}
	if s.Startup.Screen != nil {
		g.startup = *s.Startup.Screen
	}
	view := scenerender.Config{World: project.PlayWorld(guid), Surface: !studio, GeometryRules: s.Geometry}
	if f, ok := source.(*files); ok && f.baker != nil {
		view.GeometrySource = f.baker.OutputSource
	}
	g.view = scenerender.NewPlugin(view)
	var plugins []core.Plugin
	if studio {
		graphics.RedrawOnChange = false // Studio asks for each picture; see picture
		graphics.BackgroundRayPipelines = !graphics.NoBackgroundPrewarm
	} else {
		frame.Title = cmp.Or(frame.Title, "Game")
		if g.startup != "" {
			frame.StartupScreen = g.startupScreen
		}
		if frame.RedrawOnChange {
			frame.NeedsDraw = g.screensChanged
		}
		g.win = window.NewPlugin(frame)
		g.lock = g.win.SetPointerLocked
		plugins = append(plugins, g.win)
	}
	plugins = append(plugins, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(graphics),
		store.NewPlugin(), types{}, assets.NewPlugin(assets.Config{Source: source}), physics.NewPlugin(), g.view,
		gameplay.Plugin{Before: []string{scripting.UpdateSystem}}, entity.Plugin{}, scripting.NewPlugin(), g)
	return g, core.NewApp(withTerrain(append(plugins, rules...))...), nil
}

// Studio can author terrain in any project. Keep the game's plugin when it
// supplies one, including its own prop meshes and base landscape.
func withTerrain(plugins []core.Plugin) []core.Plugin {
	for _, p := range plugins {
		if p != nil && p.ID() == terrain.ID {
			return plugins
		}
	}
	return append(plugins, terrain.NewPlugin(terrain.DefaultConfig()))
}

// types are the components of 2D maps that the physics plugin does not know.
type types struct{ core.BasePlugin }

func (types) ID() string                  { return "starter.types" }
func (types) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (types) Build(a *core.App) error     { return map2d.RegisterOwn(a) }

// game plays one scene.
type game struct {
	core.BasePlugin
	checkpoint     *checkpointSession
	sceneDigest    [32]byte
	root, scene    string
	world          *core.World
	lock           func(bool)
	walk           walker
	monitor        *runtimeplay.Monitor
	liveHost       attach.Plugin
	generation     uint64
	performance    perf.Source
	diagnose       bool
	probe          *startupProbe
	lastDiagnosis  time.Time
	lastStatus     string
	memoryReported bool
	timing         *logicSample
	baseline       runtimeplay.ProfileBaseline

	first   string // the scene that the game starts with
	startup string // the screen that opens first
	ui      *gameui.UI
	events  []core.InputEvent // of the ticks since the screens last had input
	last    time.Time
	win     *window.Plugin
	view    *scenerender.Plugin
	over    overlay
}

func (*game) ID() string                  { return "starter.game" }
func (*game) Requires() []core.Capability { return []core.Capability{world.Capability} }

func (g *game) Build(a *core.App) error {
	if g.monitor != nil || g.diagnose {
		if err := a.AddSystem(core.Update, core.System{Name: "starter.profile.report", Alone: true, Run: g.timingUpdate}); err != nil {
			return err
		}
	}
	if err := a.AddSystem(core.FixedUpdate, core.System{Name: "starter.events", ReadsRes: core.Types(core.T[*core.InputSnapshot]()), Run: g.collect}); err != nil {
		return err
	}
	if err := a.AddSystem(core.PreUpdate, core.System{Name: "starter.input", ReadsRes: core.Types(core.T[*gfx.Packets]()), Run: g.input}); err != nil {
		return err
	}
	if g.win != nil {
		if err := g.addOverlay(a, g.win); err != nil {
			return err
		}
	}
	return g.walk.build(a, g)
}

func (g *game) Init(a *core.App) error {
	s, err := project.ReadSaved(a, g.root, g.scene)
	if err != nil {
		return err
	}
	if g.sceneDigest, err = g.sourceDigest(g.scene, s.AnimationNames()); err != nil {
		return err
	}
	resume := g.checkpoint != nil && g.checkpoint.resume != nil
	if resume {
		err = g.resumeCheckpoint(a, s)
	} else {
		g.world, err = s.Play(a)
	}
	if err != nil {
		return err
	}
	g.performance, _ = a.Resource[perf.Source]()
	g.beginDiagnosis()
	if err := g.openScreens(a, g.startup); err != nil {
		return fmt.Errorf("screens: %w", err)
	}
	if resume {
		g.checkpoint.resume = nil
	}
	if g.monitor != nil {
		group, err := a.NewTaskGroup("starter.history", nil)
		if err != nil {
			return err
		}
		return g.monitor.StartWriter(group)
	}
	return nil
}

// picture draws the last frame at the size of Studio's view.
func (g *game) picture(a *core.App, img *image.RGBA) error {
	packets, ok := a.Resource[*gfx.Packets]()
	if !ok {
		return errors.New("nothing draws")
	}
	src, ok := packets.Front()
	if !ok || src == nil {
		return nil
	}
	st, _ := world.StoreOf(g.world)
	w, h := img.Rect.Dx(), img.Rect.Dy()
	v, ok := camera(st, float32(w)/float32(h))
	if !ok {
		return errors.New("the scene has no camera: add one in Studio")
	}
	v.Target, v.Width, v.Height = gfx.TargetOffscreen, uint32(w), uint32(h)
	p := *src
	p.Views = []gfx.View{v}
	r := a.MustResource[gfx.Renderer]()
	if err := r.Render(&p); err != nil {
		return err
	}
	if err := r.(*render.Renderer).ReadView(0, img.Pix); err != nil {
		return err
	}
	g.paintScreens(img)
	if g.probe != nil {
		g.recordPreview(time.Now(), !r.Settled(p.Revision).Incomplete)
	}
	return nil
}

// files are the engine's own shapes and the assets of the project.
type files struct {
	*assets.MemSource
	baker *bake.Baker
}

func openFiles(root string) (*files, error) {
	f := &files{MemSource: assets.NewMemSource()}
	for _, b := range shapes.Assets() {
		if err := f.Put(b); err != nil {
			return nil, err
		}
	}
	dir := filepath.Join(root, "assets")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return f, nil
	}
	// The cache belongs to the person who plays: the game's own folder may
	// be read-only.
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	f.baker, err = bake.Open(bake.Config{Root: dir, CacheDir: filepath.Join(cache, "trogon-starter")})
	if err != nil {
		return nil, fmt.Errorf("assets: %w", err)
	}
	return f, nil
}

// Open implements assets.Source.
func (f *files) Open(ctx context.Context, id contract.GUID) ([]byte, error) {
	b, err := f.MemSource.Open(ctx, id)
	if err != nil && f.baker != nil {
		return f.baker.Open(ctx, id)
	}
	return b, err
}

func (f *files) close() {
	if f.baker != nil {
		_ = f.baker.Close()
	}
}
