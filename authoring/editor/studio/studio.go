// Package studio is the Studio window: it opens independent scenes as
// transform markers, a screen and a character preset. A program
// composes its own plugins into it through Config.
package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/authoring/editor/studio/internal/framequeue"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/link"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/presentation/text/shape"
)

// Config names what Studio opens and the plugins to add to its own.
type Config struct {
	// GameExport runs outside the UI thread with the same snapshot as Play.
	// Return the published package path for the status line.
	GameExport func(context.Context, []byte) (string, error)
	// GameSnapshot prepares a private, immutable copy of the current edit for
	// the Go preview process, including any edits that have not yet been saved.
	GameSnapshot          func(*core.World, project.Settings) ([]byte, error)
	PreviewMaxMemoryBytes uint64 // optional Linux address space ceiling for each preview executable
	// Accessibility receives an owned snapshot on the UI thread after
	// each overlay repaint. A slow adapter should queue it and return.
	Accessibility func(AccessibilitySnapshot)
	// AccessibilityActions optionally accepts UI actions from a trusted adapter.
	AccessibilityActions *AccessibilityActions
	// UserSettingsDir holds personal favorites and portable presets. Leave
	// empty for session-only favorites in embedded editors.
	UserSettingsDir string
	Project         string // project directory
	Preview         string // trusted Go main package directory for separate-process scene Play
	TrainPGO        string // collect a CPU profile per Go preview in this directory
	GamePGO         string // use this CPU profile for Go preview and package builds
	LiveFunctions   string // trusted source directory for plugin/livego functions
	PreviewWatch    string // optional source tree for rebuilding a preview with shared packages
	Scenes          string // scenes relative to Project, separated by commas
	Screen          string // screen file relative to Project, created when saved; empty for none
	// PlayScreen supplies trusted game bindings when starting UI Design
	// Play. The path is relative to Project and slash-separated. Returning
	// (nil, nil) uses the adjacent preview file or designer placeholders.
	// An error stops Play. Projects cannot register this function on disk.
	PlayScreen func(path string) (*ScreenPlay, error)
	Character  string // character preset relative to Project; empty for none
	Recover    bool   // reopen the last session and replay unsaved edits
	// Plugins are composed into the app after Studio's own. One that
	// registers an extension.Command in Build gets a button under
	// Extensions. Use extension.Settings for project settings pages and
	// extension.Workspaces to add full-window tools.
	Plugins []core.Plugin
	// OptionalPlugins are trusted plugins the project may disable on restart.
	// Plugins above and Studio's built-ins are always required.
	OptionalPlugins []core.Plugin
	// Extensions enables explicit installation and handoff in standalone Studio.
	Extensions *ExtensionHost
	// UpdateReady optionally receives the version prepared for the next launch.
	// The standalone command owns the update. Embedders can leave this nil.
	UpdateReady     <-chan string
	Settings        *Settings
	Profile         string                // named setup requested by the standalone host
	ProjectSettings *project.FileSettings // shared settings read by the standalone host
	ApplySettings   func(Settings) (Feeds, error)
	PrepareRestart  PrepareRestart
	Resume          *Resume // restore view state alongside journal recovery
	Live            <-chan LiveChange
	// OpenProject receives the folder that was chosen in place of this
	// project, once Run has closed the window. Without it Studio offers no
	// other project.
	OpenProject func(dir string)
	// StartPage opens with the list of projects only. Project is then a
	// folder nobody works in.
	StartPage bool
	// KeepScenes opens the scenes that were open last time, even if they
	// are not the ones in Scenes. Set it when nobody asked for a scene.
	KeepScenes bool
}

// Run opens the window and returns when it closes. Call it from the main
// goroutine after runtime.LockOSThread.
func Run(ctx context.Context, cfg Config) error {
	e := &studio{root: cfg.Project, path: cfg.Scenes, screenPath: cfg.Screen, charPath: cfg.Character, recover: cfg.Recover, plugins: cfg.Plugins, updateReady: cfg.UpdateReady}
	e.staged = true
	e.game.dir, e.game.watch = cfg.Preview, cfg.PreviewWatch
	e.game.trainPGO, e.game.pgo, e.game.functions = cfg.TrainPGO, cfg.GamePGO, cfg.LiveFunctions
	e.game.snapshot = cfg.GameSnapshot
	e.game.export = cfg.GameExport
	e.design.start = cfg.PlayScreen
	e.game.limit = cfg.PreviewMaxMemoryBytes
	e.access.publish = cfg.Accessibility
	e.access.actions = cfg.AccessibilityActions
	e.restart, e.resume, e.live = cfg.PrepareRestart, cfg.Resume, cfg.Live
	e.prefs, e.apply = cfg.Settings, cfg.ApplySettings
	e.shared = cfg.ProjectSettings
	e.optional = cfg.OptionalPlugins
	e.extensions = cfg.Extensions
	if len(e.optional) > 0 && e.shared == nil {
		f, err := project.ReadProfile(cfg.Project, cfg.Profile)
		if err != nil {
			return err
		}
		e.shared = f
	}
	e.userDir = cfg.UserSettingsDir
	e.profileName = cfg.Profile
	if e.shared != nil {
		if err := e.shared.Values.Validate(); err != nil {
			return err
		}
		if err := e.configureProject(e.shared.Values); err != nil {
			fmt.Fprintln(os.Stderr, project.SettingsFile, err)
		}
	}
	if e.prefs != nil {
		if err := e.prefs.validate(); err != nil {
			return err
		}
		e.setIdle()
	}
	if e.resume != nil {
		e.recover = true
	}
	e.openOther, e.start, e.keepTabs = cfg.OpenProject, cfg.StartPage, cfg.KeepScenes
	if err := e.noteProject(); err != nil {
		fmt.Fprintln(os.Stderr, "Recent projects:", err)
	}
	e.setProgram()
	err := e.run(ctx)
	if err == nil && e.next != "" && e.openOther != nil {
		e.openOther(e.next)
	}
	return err
}

type studio struct {
	program    *codePreview
	lastOutput image.Point // framebuffer size of the last layout, even when invalidated
	prefab     prefabPanel
	asking     *pointing // what the next click in the view chooses
	core.BasePlugin
	session
	common commonState
	sim    *sim3D // the 3D physics of Play, while it runs
	rooms
	game gameView
	playState
	out       output
	colliders colliderView
	stats     frameStats
	windowState
	outlineErr            error // the first one, logged once
	view                  viewport
	mapLayer              mapLayer
	tiles                 tilePanel
	machineLayer          machineGPU
	figures               figureLayer
	staged                bool // the character view opens on the stage
	previewDoc            *previewDocument
	cameraLayer           cameraLayer
	previewVisible        bool
	surfaceEditor         *surfaceEditor
	surfaceLayer          surfaceGPU
	win                   *window.Plugin
	root, path            string
	screenPath            string // of the screen view
	design                design
	charPath              string // the character preset of the character view
	char                  characterView
	recover, upload, ctrl bool
	restart               PrepareRestart
	idle                  time.Duration
	quietSince            time.Time
	resume                *Resume
	liveState
	preferences
	filesState
	componentSet         project.ComponentSet
	placementRecording   *placementRecording
	animationKeys        keyClipboard
	componentScanPending bool
	updateReady          <-chan string
	updateVersion        string
	status               string
	failed               string // the status that reports the last error
	events               []core.InputEvent
	pads                 []core.InputEvent // of the gamepads
	work                 framequeue.Queue  // the steps the inputs system leaves for the safe point
	pointerX, pointerY   float32
	displayScale         float64         // host pixels per point at the last paint
	painted              image.Point     // pixels of the last paint, zero when it is out of date
	layer                *image.RGBA     // the paint, without a gpu
	gpu                  *gpuUI          // draws the paint in the window's frame, nil for layer
	changed              image.Rectangle // redrawn inside the layer since it was shown
	size                 image.Point     // the overlay in logical points
	mouse                image.Point     // the pointer, in logical points
	labels               labels
	buttons              []button
	access               accessibility
	drag                 *drag
	pendingPick          *pixelPick
	componentFields      bool
	propBrush            uuid.UUID
	brushSize, brushMode int
	sourceTop            int
	look                 *lookDrag
	landed               uint8 // keys of a finished flight that are still down
	memory               viewMemory
	menu                 *popup
	tips                 tips
	numbers              numberFields
	tour                 tour
	show3D               viewShow
	quarters             quarters
	refusal              refusalNote
	tabPlaces            []tabPlace
	picture              viewPicture
	pictures             string // where pictures go; empty for the usual folder
	ruler                ruler
	spoke                statusMark
	flow                 flowState
	browse               func(address string) error // opens the manual; nil for the browser
	parts                partList
	wheel                float32 // part of a step that a fine wheel has turned
	press                viewPress
	clip                 *objectClip               // what Ctrl+C copied
	clipSeen             string                    // what the desktop's clipboard held when clip was set
	alt                  bool                      // held
	angles               map[uuid.UUID]typedAngles // of rotations typed in the inspector
	handles              gizmoMode
	cubeImage            *image.RGBA
	handleImage          *image.RGBA
	localPivot           bool
	land                 *terrain.Plugin
	landDrawn            uint64 // land's uploads when the window last drew
	recording            *recording
	compare              routeComparison
	holdIndex            int // selected input hold in the 2D inspector
	fieldTop             int // first row of the 2D inspector's page
	fieldPage            int // rows visible below the route inspector
	ticks                int // simulation ticks since the last preview step
	versions             fileHistory
	hearing              soundCheck
	tester               agentTester
	commands             *extension.Registry
	workspaces           []extension.Workspace
	activeWorkspace      *extension.Panel
	assetPanel           *assetPanel
	tree                 treeState
	dropped              []string // files dropped on the window, waiting to be imported
	commandPage          int      // first extension in the hierarchy menu
	modules              []module.Page
	library              *library // the project's assets; nil in tests
	plugins              []core.Plugin
	optional             []core.Plugin
	extensions           *ExtensionHost
	extensionReload      *extensionReload
	required             []core.Plugin
	graphics             graphicsControl
	sceneRenderer        *scenerender.Plugin
	geometryView         scenerender.GeometryView
	frameReport          frameReport
	log                  *slog.Logger
	err                  error

	assetDock
	shot cameraShot // what the selected camera sees
}

func (e *studio) run(ctx context.Context) error {
	// Keep swapchain VSync, but avoid gating redraws on a Wayland frame
	// callback that can remain pending with NVIDIA and virtual KWin.
	if runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, set := os.LookupEnv("GOGPU_WAYLAND_FRAME_CALLBACK"); !set {
			if err := os.Setenv("GOGPU_WAYLAND_FRAME_CALLBACK", "0"); err != nil {
				return err
			}
		}
	}
	e.log = slog.New(core.NewRedactHandler(e.out.log.handler(slog.NewTextHandler(os.Stderr, nil))))
	e.win = window.NewPlugin(e.windowConfig(e.log))
	var err error
	if e.library, err = openLibrary(e.root, link.Tools(), e.log); err != nil {
		return err
	}
	sceneConfig := scenerender.Config{World: "viewport", Surface: true, Panel: e.panel, OverrideViewport: e.overrideViewport, ViewportLighting: e.viewportLighting, Log: e.log, OnPendingChanged: func() { e.upload = true }}
	if e.library.baker != nil {
		sceneConfig.GeometrySource = e.library.baker.OutputSource
	}
	if e.shared != nil {
		sceneConfig.GeometryRules = e.shared.Values.Geometry
	}
	renderer := scenerender.NewPlugin(sceneConfig)
	e.sceneRenderer = renderer
	if land, own := landPlugin(e.plugins, e.log); own {
		e.land, e.plugins = land, append(e.plugins, land)
	} else {
		e.land = land
	}
	e.required = append([]core.Plugin{e.win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(render.Config{Logger: e.log, RetainGISources: true}), store.NewPlugin(), map2d.Plugin{}, assets.NewPlugin(assets.Config{Source: e.library, Watch: e.library.baker != nil, Log: e.log}), renderer, e}, e.plugins...)
	plugins := e.required
	if len(e.optional) > 0 {
		plugins, err = e.composePlugins(e.shared.Values.DisabledPlugins)
		if err != nil {
			return errors.Join(err, e.library.close())
		}
	}
	app := core.NewApp(plugins...)
	// A frame may advance several ticks. Copy the events at each tick
	// boundary so that a slow frame cannot swallow a click. All editor
	// work stays outside the simulation, in Update and the next safe point.
	if err := app.SetTickObserver(func(time.Duration) {
		snap := app.Input().Snapshot()
		if e.recording != nil {
			e.recording.sample(snap)
		}
		for _, ev := range snap.Events() {
			if ev.Device == core.DeviceGamepad {
				e.pads = append(e.pads, ev)
			} else {
				e.events = append(e.events, ev)
			}
		}
		e.ticks++
	}); err != nil {
		return errors.Join(err, e.library.close())
	}
	return errors.Join(e.win.Drive(ctx, app), e.err, e.library.close())
}

// windowConfig describes Studio's window. The fields of the screen view need
// the text that is typed, not only the keys.
func (e *studio) windowConfig(log *slog.Logger) window.Config {
	opts := e.options()
	width, height := e.startSize()
	return window.Config{
		Title: e.windowTitle(), Width: width, Height: height, Logger: log, TextInput: true,
		OnCloseRequest: e.deferClose,
		NoVSync:        !opts.VSync, LowPower: opts.LowPower, MaxFPS: opts.MaxFPS,
		NeedsDraw: e.needsDraw, RedrawOnChange: true,
	}
}

func (*studio) ID() string { return "editor" }
func (*studio) Requires() []core.Capability {
	return []core.Capability{platform.CapWindow, gfx.CapRenderer, world.Capability}
}

// The default requests four samples a pixel, with automatic fallback.
func smooth(r *render.Renderer, mode int) error {
	switch mode {
	case 1:
		return r.SetAntiAliasing(render.AAAuto)
	case 2:
		return r.SetAntiAliasing(render.AAFXAA)
	case 3:
		return r.SetAntiAliasing(render.AAOff)
	}
	if r.SetAntiAliasing(render.AAMSAA4x) == nil {
		return nil
	}
	return r.SetAntiAliasing(render.AAAuto)
}

func (e *studio) Init(a *core.App) error {
	e.performance, _ = a.Resource[perf.Source]()
	e.simulate = e.simulation
	if pk, ok := a.Resource[*gfx.Packets](); ok {
		pk.AddChangeSource(e.machineChanged)
	}
	if e.win != nil {
		fonts, err := a.NewTaskGroup("studio.fonts", nil)
		if err != nil {
			return err
		}
		if err := fonts.Go("fallback", func(context.Context) error {
			shape.WarmSystemFonts()
			return nil
		}); err != nil {
			return err
		}
		if e.gpu, err = newGPU(e.win.Host()); err != nil {
			e.log.Warn("studio: the GPU cannot draw the UI, painting it with the CPU", "err", err)
		}
	}
	if dev, ok := a.Resource[gfx.Device](); ok {
		if surface, ok := dev.(gfx.SurfaceDevice); ok {
			if r, ok := a.MustResource[gfx.Renderer]().(*render.Renderer); ok {
				if err := e.bindGraphics(r); err != nil {
					return err
				}
				if err := r.PrewarmBuiltins(surface.SurfaceFormat()); err != nil {
					return err
				}
			}
		}
	}
	err := e.openRooms(a)
	if errors.Is(err, document.ErrRecovery) {
		return fmt.Errorf("%w: pass -recover to replay edits", err)
	}
	if err != nil {
		return err
	}
	// Tests call Init themselves, outside the App's plugin Init, and keep
	// writing on the UI thread.
	if e.win != nil && e.program == nil {
		g, err := a.NewTaskGroup("studio.writers", nil)
		if err != nil {
			return err
		}
		if err := e.startWriters(g); err != nil {
			return err
		}
		e.wakeSave = func() { _ = a.Post(e.pollSave) }
	}
	if err := e.openScreen(a); err != nil {
		if errors.Is(err, document.ErrRecovery) {
			return fmt.Errorf("%w: pass -recover to replay edits", err)
		}
		return err
	}
	if err := e.openCharacter(a); err != nil {
		if errors.Is(err, document.ErrRecovery) {
			return fmt.Errorf("%w: pass -recover to replay edits", err)
		}
		return err
	}
	e.commands = extension.Commands(a)
	e.workspaces = extension.Workspaces(a).List()
	if e.game.export != nil {
		if err := e.registerExport(a); err != nil {
			return err
		}
	}
	e.modules = extension.Settings(a).List()
	if err := e.view.init(a); err != nil {
		return err
	}
	if e.program == nil {
		g, err := a.NewTaskGroup("studio.history", nil)
		if err != nil && !errors.Is(err, core.ErrLifecycle) { // tests call Init themselves
			return err
		}
		if err == nil {
			e.openFileHistory(g)
		}
	}
	e.view.focus = e.current().pose.Position
	e.view.distance = float32(e.options().CameraDistance)
	e.view.configure(e.options())
	if e.shared != nil {
		if err := e.view.preview(e.shared.Values.Preview, true); err != nil {
			return err
		}
	}
	e.recallCamera()
	e.startView()
	e.restore(e.resume)
	if e.win != nil && e.program == nil {
		e.openDesktop()
	}
	if e.live != nil {
		e.initLive()
	}
	if err := e.view.sync(&e.session); err != nil {
		return err
	}
	if err := e.openAssets(a); err != nil {
		return err
	}
	if e.resume != nil {
		e.resume.Opened = true
	}
	if e.start {
		e.openProjects()
	}
	e.welcome()
	e.greet()
	return nil
}

func (e *studio) Build(a *core.App) error {
	if err := gameplay.Register(a); err != nil {
		return err
	}
	if err := registerParts(a); err != nil {
		return err
	}
	if err := registerPlayerSettings(a); err != nil {
		return err
	}
	e.work.Log = e.log
	if err := a.AddSystem(core.Update, core.System{Name: "editor.inputs", Run: func(*core.SystemCtx) {
		events, ticks := e.events, e.ticks
		pads := e.pads
		e.events, e.pads, e.ticks = e.events[:0], e.pads[:0], 0
		post := func(fn func()) {
			if err := e.work.Add(a.Post, fn); err != nil {
				e.err = err
				a.RequestQuit()
			}
		}
		// Local input (especially window focus changes) takes priority. Run
		// the request against the displayed controls before advancing Play.
		accessInput := len(events) == 0 && e.access.actions != nil && e.access.actions.pending.Load() != nil
		if accessInput {
			post(e.pollAccessibility)
		}
		// The running copy steps between frames, where a failure may
		// destroy it.
		if ticks > 0 {
			post(func() { e.advance(e.slowed(ticks)) })
		}
		if len(pads) > 0 {
			post(func() {
				for _, ev := range pads {
					e.padInput(ev)
				}
			})
		}
		post(func() {
			if s := e.sheet; s != nil && s.animate != nil && s.animate(time.Now()) {
				e.painted = image.Point{}
			}
			e.stepDesign(time.Now())
			e.stepOver(time.Now())
			if m := e.menu; m != nil {
				if b, ok := m.body.(*picturePicker); ok {
					b.poll(e)
				}
			}
			e.stepFly(time.Now())
			e.pollRuntimeMCP()
			e.endSim()
			e.stepPress(time.Now())
			e.stepRefusal(time.Now())
			e.stepTip(time.Now(), slices.ContainsFunc(events, func(ev core.InputEvent) bool { return ev.Kind == core.InputPress }))
			e.stepTour()
			e.pollUpdate()
			e.pollLive()
			e.pollGame()
			e.pollOutput(time.Now())
			e.pollRouteComparison()
			e.pollGameplayChecks()
			e.pollAssetPanel()
			e.takeDrops()
			e.importDropped()
		})
		if e.view.meshes.poll() {
			post(e.redraw)
		}
		moved := false
		for i, ev := range events {
			if ev.Kind == core.InputFocus && ev.X != 0 {
				post(func() { e.componentScanPending = true })
			}
			if ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 {
				post(func() { // also under a dialog
					e.releaseOver(ev)
					if e.sim != nil {
						e.sim.keys = 0
					}
				})
			}
			// A key can come up while a sheet or a question has the input.
			if ev.Kind == core.InputRelease && ev.Device == core.DeviceKeyboard && flyKeys[ev.Code]|walkKeys[ev.Code] != 0 {
				post(func() { e.flyRelease(ev.Code); e.walkRelease(ev.Code) })
			}
			post := e.numberFirst(post, ev)
			if ev.Kind == core.InputPointer {
				e.pointerX, e.pointerY = ev.X, ev.Y
				moved = true
			}
			if e.closing != nil || e.quitApproved {
				x, y := e.pointerX, e.pointerY
				post(func() { e.closeInput(ev, x, y) })
				moved = false
				continue
			}
			if e.game.host != nil {
				x, y := e.pointerX, e.pointerY
				post(func() { e.gameInput(ev, x, y) })
				moved = false
				continue
			}
			if e.sheet != nil {
				x, y := e.pointerX, e.pointerY
				post(func() { e.sheetInput(ev, x, y) })
				moved = false
				continue
			}
			if ev.Device == core.DeviceKeyboard && ev.Code >= platform.KeyF1 && ev.Code <= platform.KeyF12 && (ev.Kind == core.InputPress || ev.Kind == core.InputRelease) {
				if ev.Kind == core.InputPress {
					post(func() { e.functionShortcut(ev.Code) })
				}
				continue
			}
			if e.panelOpen && ev.Kind == core.InputText {
				post(func() { e.searchText(rune(ev.X)) })
				continue
			}
			if ev.Kind == core.InputFocus {
				post(func() { e.access.inactive = ev.X == 0; e.painted = image.Point{} })
			}
			blur := ev.Kind == core.InputFocus && ev.X == 0
			if blur || ev.Kind == core.InputReset {
				post(func() { e.access.shift, e.alt = false, false; e.access.returns = nil; e.leaveControls() })
			}
			if e.design.on && !e.panelOpen {
				if framequeue.PassedOver(events, i) {
					continue
				}
				x, y := e.pointerX, e.pointerY
				post(func() {
					if e.assetInput(ev, x, y) {
						return
					}
					if ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard && modifiers[ev.Code] == 0 &&
						e.design.on && !e.panelOpen && e.controlKey(ev.Code, e.design.mods.IsCtrl(), e.design.mods.IsShift()) {
						return
					}
					if (e.access.focus != "" || e.access.browsing) && ev.Kind == core.InputText {
						return
					}
					if ev.Kind == core.InputPress && ev.Device == core.DeviceMouse {
						e.leaveControls()
					}
					if ev.Kind == core.InputText && e.typedKey(rune(ev.X)) || ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard && modifiers[ev.Code] == 0 && e.pressKey(ev.Code, false) {
						return
					}
					e.designInput(ev, x, y)
				})
				if blur {
					post(e.lostFocus)
				}
				moved = false
				continue
			}
			if e.overTakes(ev) {
				x, y := e.pointerX, e.pointerY
				post(func() { e.overInput(ev, x, y) })
				moved = false
				continue
			}
			if ev.Kind == core.InputReset {
				post(e.cancelDrag)
			}
			if blur {
				post(e.lostFocus)
			}
			if ev.Kind == core.InputScroll {
				x, y := e.pointerX, e.pointerY
				post(func() {
					if pt, _, ok := e.logicalAt(x, y); ok {
						if !e.scrollOutput(pt, ev.Y) {
							e.scrollView(pt, ev.Y)
						}
					}
				})
				continue
			}
			if ev.Kind == core.InputRelease && ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft {
				x, y := e.pointerX, e.pointerY
				post(func() { e.pointer(x, y); e.release() })
				moved = false
			}
			if ev.Device == core.DeviceMouse && (ev.Code == platform.MouseRight || ev.Code == platform.MouseMiddle) && (ev.Kind == core.InputPress || ev.Kind == core.InputRelease) {
				x, y := e.pointerX, e.pointerY
				post(func() {
					pt, size, ok := e.logicalAt(x, y)
					switch {
					case !ok:
						e.look = nil
					case ev.Kind == core.InputPress:
						e.beginLook(pt, size, ev.Code)
					default:
						e.pointer(x, y)
						e.endLook(pt, size, image.Pt(int(x), int(y)), ev.Code)
					}
				})
				moved = false
				continue
			}
			if ev.Kind == core.InputText {
				post(func() {
					if e.dragRune(rune(ev.X)) || e.fieldText(rune(ev.X)) {
						return
					}
					if e.treeText(rune(ev.X)) || e.outputText(rune(ev.X)) {
						return
					}
					if e.assetText(rune(ev.X)) {
						return
					}
					if e.typedKey(rune(ev.X)) {
						return
					}
					e.dialogueText(rune(ev.X))
				})
				continue
			}
			if ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0 {
				e.ctrl = false
			}
			if ev.Device == core.DeviceKeyboard && (ev.Code == platform.KeyLeftShift || ev.Code == platform.KeyRightShift) {
				post(func() { e.access.shift = ev.Kind == core.InputPress })
				continue
			}
			if ev.Device == core.DeviceKeyboard && (ev.Code == platform.KeyLeftControl || ev.Code == platform.KeyRightControl) {
				e.ctrl = ev.Kind == core.InputPress
				post(e.redrag)
				continue
			}
			if ev.Device == core.DeviceKeyboard && (ev.Code == platform.KeyLeftAlt || ev.Code == platform.KeyRightAlt) {
				post(func() { e.alt = ev.Kind == core.InputPress })
				continue
			}
			if ev.Kind != core.InputPress || ev.Device != core.DeviceKeyboard && (ev.Device != core.DeviceMouse || ev.Code != platform.MouseLeft) {
				continue
			}
			x, y := e.pointerX, e.pointerY
			ctrl := e.ctrl
			post(func() {
				if ev.Device == core.DeviceMouse {
					e.click(x, y, ctrl)
				} else if !e.walkKey(ev.Code, ctrl) && !e.pressKey(ev.Code, ctrl) {
					e.execute(ev.Code, ctrl)
				}
			})
		}
		if moved {
			x, y := e.pointerX, e.pointerY
			post(func() { e.pointer(x, y) })
		}
		// Decide only after processing the entire frame, including its last input.
		post(func() {
			if e.finishClose() {
				a.RequestQuit()
				return
			}
			e.pollCode()
			e.pollGoComponents()
		})
		if e.restart != nil || e.prefs != nil || e.extensionReload != nil {
			hadInput := len(events) > 0 || accessInput
			post(func() {
				now := time.Now()
				e.autoSave(now, hadInput)
				if e.extensionReload != nil {
					e.tryExtensionReload(now, hadInput)
				} else if e.tryRestart(now, hadInput) {
					a.RequestQuit()
				}
			})
		}
	}}); err != nil {
		return err
	}
	if err := a.AddSystem(core.Render, core.System{Name: "editor.map", ReadsRes: core.Types(core.T[*gfx.Packets]()), Before: []string{render.SystemDraw}, WritesRes: core.Types(core.T[gfx.Renderer]()), Run: func(ctx *core.SystemCtx) {
		w, h := e.win.FramebufferSize()
		if w < 1 || h < 1 {
			return
		}
		renderer, _ := ctx.Resource[gfx.Renderer]()
		r, _ := renderer.(*render.Renderer)
		e.prepareView(r, image.Pt(w, h))
		e.shootCamera(r, ctx.MustResource[*gfx.Packets]())
		e.shootQuarters(r, ctx.MustResource[*gfx.Packets]())
		e.shootPicture(r, ctx.MustResource[*gfx.Packets]())
		e.readColour(a, r, ctx.MustResource[*gfx.Packets](), image.Pt(w, h))
		if d := e.frameReport.inspect; d != nil && d.queued && r != nil {
			packet, _ := ctx.MustResource[*gfx.Packets]().Front()
			d.capture(r, packet)
			e.painted = image.Point{}
		}
	}}); err != nil {
		return err
	}
	return a.AddSystem(core.Render, core.System{Name: "editor.overlay", After: []string{render.SystemDraw}, ReadsRes: core.Types(core.T[*gfx.Packets]()), WritesRes: core.Types(core.T[gfx.Renderer]()), Run: func(ctx *core.SystemCtx) {
		// Device recovery can replace the renderer during render.SystemDraw.
		renderer, _ := ctx.Resource[gfx.Renderer]()
		r, _ := renderer.(*render.Renderer)
		if err := e.bindGraphics(r); err != nil {
			e.fail(err)
		}
		w, h := e.win.FramebufferSize()
		if w < 1 || h < 1 {
			return
		}
		e.readPick(a, ctx, image.Pt(w, h))
		e.endStats(time.Now())
		if r != nil {
			e.readFigure(r)
		}
		if err := e.present(image.Pt(w, h)); err != nil {
			e.err = err
			a.RequestQuit()
		}
	}})
}

// pollUpdate runs at the same safe point as the other UI work. Never
// replace the status message of an edit or make the frame wait on a build.
func (e *studio) pollUpdate() {
	select {
	case tag := <-e.updateReady:
		e.updateReady = nil
		e.updateVersion = tag
		e.painted = image.Point{}
	default:
	}
}

// present draws the UI over the scene in the frame of a window of out pixels,
// painting it first if it changed.
func (e *studio) present(out image.Point) error {
	e.ensureLayout(out, e.win.ScaleFactor())
	e.upload, e.landDrawn = false, e.land.Uploads()
	part := e.changed
	e.changed = image.Rectangle{}
	if e.gpu == nil {
		return e.win.DrawOverlayRegion(e.layer, part)
	}
	if err := e.gpu.commit(); err != nil {
		return err
	}
	return e.win.DrawFrame(e.gpu.draw)
}

// Shutdown runs once the GPU is idle, before its device closes.
func (e *studio) Shutdown(*core.App) error {
	e.releaseWorkspace()
	runtimeErr := e.stopRuntimeMCP()
	saveErr := e.endSave()
	e.leaveCameras(true)
	if err := e.keepDesktop(); err != nil {
		e.log.Warn("studio: the size of the window is not kept", "err", err)
	}
	playErr := e.design.stopPlay()
	e.machineLayer.release()
	e.figures.release()
	e.surfaceLayer.release()
	e.mapLayer.close()
	if e.gpu != nil {
		e.gpu.close()
		e.gpu = nil
	}
	return errors.Join(runtimeErr, saveErr, playErr, e.char.closeSpeech(), e.stopSound(), e.closeStage(), e.game.close(), e.flow.close(), e.hearing.close(), e.tester.close())
}

func (e *studio) execute(key platform.Key, ctrl bool) {
	e.act()
	if e.closing != nil || e.quitApproved {
		e.closeKey(key)
		return
	}
	if e.numberKey(key, ctrl) {
		return
	}
	e.pendingPick, e.press.down = nil, false
	if e.fieldKey(key, ctrl) || e.treeKey(key, ctrl) || e.outputKey(key, ctrl) || e.assetKey(key, ctrl) {
		return
	}
	if e.dockDrag() != nil {
		e.stopDock(false)
		if key == platform.KeyEscape {
			return
		}
	}
	if e.game.host != nil {
		if key == keyPlay || key == platform.KeyEscape {
			e.stopGame()
		}
		return
	}
	if e.char.draft != nil {
		e.leaveControls()
		e.dialogueKey(key, ctrl)
		return
	}
	if e.flyKey(key, ctrl) {
		return
	}
	e.look = nil
	if e.sheet != nil {
		e.sheetKey(key, ctrl)
		return
	}
	if e.menu != nil {
		if !e.bodyKey(key, ctrl) {
			e.menuKey(key)
		}
		return
	}
	if e.controlKey(key, ctrl, e.access.shift) {
		return
	}
	if d := e.previewDoc; d != nil {
		switch key {
		case platform.KeyEscape:
			e.closePreview(false)
		case platform.KeyLeft:
			d.step(-1)
		case platform.KeyRight:
			d.step(1)
		case platform.KeyS:
			if ctrl {
				_ = d.save(e.root)
			}
		}
		e.painted = image.Point{}
		return
	}
	if e.surfaceEditor != nil {
		if key == platform.KeyEscape {
			e.closeSurface(false)
		}
		if ctrl && key == platform.KeyS {
			e.surfaceEditor.result(e.surfaceEditor.doc.Save())
		}
		e.painted = image.Point{}
		return
	}
	if e.frameReport.open {
		switch key {
		case platform.KeyEscape:
			e.closeFrameReport()
		case platform.KeyLeft:
			e.frameReport.page--
		case platform.KeyRight:
			e.frameReport.page++
		case platform.KeyR:
			e.captureFrame()
		}
		e.painted = image.Point{}
		return
	}
	if e.char.machine != nil {
		e.machineKey(key, ctrl)
		e.redraw()
		return
	}
	if e.char.reimport != nil {
		e.reimportKey(key, ctrl)
		e.redraw()
		return
	}
	if e.compare.run != nil {
		e.comparisonKey(key)
		return
	}
	if e.recording != nil {
		if key == keyPlay || key == platform.KeyEscape {
			e.stopRecording(key == keyPlay)
		}
		return
	}
	if ctrl && key == platform.KeyPeriod {
		e.openProjectPanel()
		return
	}
	if ctrl && key == platform.KeyComma {
		e.toggleSettings()
		return
	}
	if e.panelOpen {
		e.settingsKey(key, ctrl)
		return
	}
	if key == keyPlay && e.play == nil && e.design.live == nil && e.conflict == nil && e.options().SaveBeforePlay && !e.savePending("Play paused") {
		return
	}
	if e.design.on {
		e.designKey(key, ctrl)
		return
	}
	if e.char.on {
		e.characterKey(key, ctrl)
		e.redraw()
		return
	}
	if e.logic.checks != nil && e.logicOpen() && (key == platform.KeyEscape || key == keyPlay) {
		e.closeGameplayChecks()
		if key == platform.KeyEscape {
			return
		}
	}
	if !ctrl && e.drag == nil && e.logicCanvas() {
		switch key {
		case platform.KeyUp, platform.KeyLeft:
			e.selectLogicStep(-1)
			return
		case platform.KeyDown, platform.KeyRight:
			e.selectLogicStep(1)
			return
		}
	}
	if e.viewNeedsFile(key, ctrl) {
		return
	}
	if key == keyPlay && e.game.dir != "" && e.playing.over == nil && e.play == nil && e.drag == nil && e.conflict == nil {
		e.startGame()
		return
	}
	id := e.current().id
	var err error
	if !ctrl && e.dragKey(key) {
		return
	}
	if e.drag != nil {
		// Any key ends a drag without an edit; Esc does nothing else.
		e.drag = nil
		if key == platform.KeyEscape {
			e.status = "Cancelled"
			e.refresh(id)
			e.redraw()
			return
		}
		e.refresh(id) // the key works on what the scene holds, not on the preview
	}
	if !ctrl && !e.access.shift && e.drag == nil && e.tileKey(key) {
		e.redraw()
		return
	}
	switch {
	case e.conflict == nil && key == platform.KeyEscape && e.rulerShown():
		e.toggleRuler()
	case e.conflict != nil:
		e.choose(key, ctrl)
		id = e.current().id
	case ctrl && (key == platform.KeyC || key == platform.KeyX || key == platform.KeyV):
		id, err = e.clipboardKey(key)
	case key == keyPlay || key == platform.KeyEscape && e.play != nil:
		if e.play == nil {
			e.route = nil
			err = e.startWalk()
			if err == nil && e.walk == nil && e.flat && slices.ContainsFunc(e.nodes, func(n node) bool { return n.role == map2d.Player }) {
				var route map2d.Route
				route, err = map2d.ReadRoute(e.scene.Document)
				if err == nil {
					e.route = map2d.NewRun(route)
				}
			}
		}
		if err != nil {
			break
		}
		changes := e.comparePlay()
		if err = errors.Join(e.toggle(), e.arrived()); err != nil {
			break
		}
		e.status = "Stopped    /    Play changes discarded"
		defer e.playToggled(changes)
		switch {
		case e.play != nil:
			e.status = "Playing a copy    /    Changes are temporary"
		case e.walk != nil:
			e.status = "Stopped    /    " + e.walkStatus() + "    /    Play changes discarded"
		case e.route != nil:
			e.status = "Stopped    /    Route " + e.route.Result().String() + "    /    Play changes discarded"
		}
	case key == keyCanvas:
		switch {
		case e.play != nil:
			err = errors.New("stop Play before opening the screen")
		default:
			e.openDesigner()
		}
	case key == keyCharacter:
		switch {
		case e.play != nil:
			err = errors.New("stop Play before opening the character")
		default:
			e.char.on, e.drag = true, nil
			e.status = "Character    /    " + e.char.ed.Path()
			if e.char.stage != nil {
				e.enterStage()
			}
		}
	case key == keyFlat:
		e.keepCamera()
		e.flat, e.drag = !e.flat, nil
		e.status = "3D view"
		e.refresh(id) // a layout shows one projection per view
		if e.flat {
			e.frameMap(e.layerSize())
			e.status = "2D view    /    XY plane, Y up"
		} else {
			e.recallCamera()
		}
	case ctrl && e.play != nil:
		err = errors.New("stop Play before editing the document")
	case ctrl && key == platform.KeyI && e.canOpenFields():
		e.propBrush = uuid.UUID{}
		e.componentFields = !e.componentFields
		e.sourceTop = 0
		e.status = "Inspector"
		if e.componentFields {
			e.status = "Drag to adjust, click to type    /    Esc to close"
		}
	case !ctrl && key == platform.KeyEscape && e.componentFields:
		e.componentFields = false
		e.status = "Inspector"
	case ctrl && key == platform.KeyS:
		e.save()
		id = e.current().id
	case ctrl && key == platform.KeyZ && e.filesNext():
		e.undoAfterFiles()
		return
	case ctrl && key == platform.KeyZ && e.filesLast():
		e.undoFiles()
		return
	case ctrl && key == platform.KeyZ:
		id, err = e.navigate(false)
		e.status = "Undo    /    " + e.scene.Path
	case ctrl && key == platform.KeyY:
		id, err = e.navigate(true)
		e.status = "Redo    /    " + e.scene.Path
	case ctrl && key == platform.KeyTab:
		id = e.nextRoom()
	case ctrl && key == keyRegenerate:
		err = e.regenerateNext()
	case ctrl && key == keyLockRoom:
		err = e.lockRoom()
	case ctrl && key == platform.KeyN && e.flat:
		id, err = e.addPiece(map2d.Solid)
		e.status = "Added tile"
	case ctrl && key == platform.KeyG && (!e.flat || e.access.shift):
		id, err = e.groupKey()
	case ctrl && key == platform.KeyG:
		id, err = e.addPiece(map2d.Goal)
		e.status = "Added goal"
	case ctrl && key == platform.KeyP && e.flat:
		id, err = e.addPiece(map2d.Player)
		e.status = "Added player"
	case ctrl && key == platform.KeyM && e.flat:
		id, err = e.addTileMap()
		e.status = "Added tile map    /    Drag over it to paint"
	case ctrl && key == platform.KeyN:
		id, err = e.add(func(p vec) vec { return e.view.above(p, .5) })
		e.status = "Added empty"
	case ctrl && key == platform.KeyB:
		id, err = e.bake()
	case ctrl && key == platform.KeyD:
		id, err = e.duplicateObjects()
	case ctrl:
		return
	case !ctrl && e.viewKey(key):
	case !ctrl && e.gizmoKey(key):
	case key == platform.KeyR:
		err = e.rerun()
	case key == platform.KeyLeftBracket:
		e.pickNode(-1)
	case key == platform.KeyRightBracket:
		e.pickNode(1)
	case key == platform.KeyDelete && (e.current().key != "" || e.play != nil):
		err = e.releaseEdit()
	case key == platform.KeyDelete:
		id, err = e.deleteObjects()
	case key == platform.KeyTab && len(e.nodes) > 0:
		id = e.nextRow()
	case key == platform.KeyF:
		e.frame()
	case key == keyDrop && !e.flat:
		err = e.dropObjects()
	case e.flat && key == platform.KeyPageUp:
		e.fieldTop -= max(1, min(6, e.fieldPage))
	case e.flat && key == platform.KeyPageDown:
		e.fieldTop += max(1, min(6, e.fieldPage))
	case e.flat && (key == platform.KeyUp || key == platform.KeyDown || key == platform.KeyLeft || key == platform.KeyRight):
		for axis, pair := range flatDirections {
			if key == pair[0] {
				err = e.move(axis, -e.stepSize())
			}
			if key == pair[1] {
				err = e.move(axis, e.stepSize())
			}
		}
	case key == platform.KeyQ:
		e.orbit(-1)
	case key == platform.KeyE:
		e.orbit(1)
	case key == platform.KeyMinus:
		e.zoom(false)
	case key == platform.KeyEqual:
		e.zoom(true)
	default:
		for axis, pair := range directions {
			if key == pair[0] {
				err = e.move(axis, -e.stepSize())
				break
			}
			if key == pair[1] {
				err = e.move(axis, e.stepSize())
				break
			}
		}
	}
	if err != nil {
		e.fail(err)
	}
	e.refresh(id)
	if key == platform.KeyTab && !ctrl {
		e.focusPicked()
	}
	e.remember()
	e.redraw()
}

// extend runs a registered command on the active scene and the selection,
// and reports its error in the status line like any other command's.
func (e *studio) extend(c extension.Command) {
	ids := e.selection()
	err := errors.New("stop Play before editing the document")
	if e.play == nil {
		err = e.commands.Run(c.ID, extension.Context{Document: e.scene.Document, Selection: ids})
	}
	e.status = fmt.Sprintf("%s    /    %d selected", c.Label, len(ids))
	if err != nil {
		e.fail(err)
	}
	e.refresh(e.current().id)
	e.remember()
	e.redraw()
}

// advance steps the running copy by the simulation ticks of a frame. A
// failure ends Play and reports it; the authored scene is as it was.
func (e *studio) advance(ticks int) {
	if ticks > 0 && e.stageOn() {
		e.char.stage.tick(e, ticks)
		return
	}
	if v := e.char.machine; v != nil && v.running && ticks > 0 {
		for range ticks {
			v.step()
		}
		e.painted = image.Point{}
		return
	}
	if e.play == nil || ticks == 0 {
		return
	}
	if l := e.runtimeMCP; l != nil && l.plugin.Playing() {
		if !l.driving {
			return
		}
	} else if e.held {
		return
	}
	if r := e.play.Graphs; r != nil {
		r.Watch = e.current().id
		if !e.logicOpen() {
			r.Traces = nil
		} else if r.Traces == nil {
			r.Traces = make(map[uuid.UUID]gameplay.Trace)
		}
	}
	rec := e.recording
	if rec != nil {
		ticks = min(ticks, len(rec.samples))
		defer func() { rec.samples = rec.samples[:0] }()
	}
	quiet := true // only the simulation changes the copy
	materialChanged := false
	for i := range ticks {
		quiet = quiet && e.sim != nil && e.quiet(e.play.Store())
		if rec != nil && (e.route.Done() || !rec.capture(rec.samples[i])) {
			break
		}
		wasDone := e.runtimeMCP != nil && e.route != nil && e.route.Done()
		e.nextInput = previewInput{}
		if err := e.play.Step(); err != nil {
			if l := e.runtimeMCP; l != nil {
				// Preview.Step has already destroyed its world. Keep the
				// failure even when the connection goes away with Play.
				l.report.Error, _, _ = strings.Cut(err.Error(), "\n")
				l.report.Live.FailedTick = e.play.Tick + 1
			}
			_ = e.char.closeSpeech()
			e.play, e.drag, e.char.aud = nil, nil, nil
			e.closeOver()
			e.recording = nil
			fmt.Fprintln(os.Stderr, err)
			cause, _, _ := strings.Cut(err.Error(), "\n")
			e.status = "Play failed    /    " + cause + "    /    Play changes discarded"
			e.failed = e.status
			e.playFailed(err)
			e.refresh(e.current().id)
			e.remember()
			e.redraw()
			return
		}
		if r := e.play.Graphs; r != nil && r.MaterialChanged {
			materialChanged = true
		}
		if e.runtimeMCP != nil {
			e.runtimeMCP.profileTick(e)
			e.runtimeEvents(wasDone)
		}
		if e.play.Tick <= maxPreviewTicks && e.canShareRuntime() {
			e.tape = append(e.tape, e.nextInput)
		}
		if err := e.play.ScriptFault; err != nil {
			e.status = e.scriptFaults(err)
			e.failed = e.status
			e.painted = image.Point{}
		}
		e.ticked()
		quiet = quiet && e.sim.seen != playMark{}
	}
	if e.route != nil {
		e.status = "Playing a copy    /    Route " + e.route.Result().String()
		if rec != nil {
			e.status = fmt.Sprintf("Recording    /    %d ticks", rec.holds.Len())
			if rec.full {
				e.status = "Hold limit reached    /    Keep or discard the route"
			}
			if e.route.Done() {
				e.status = "Recorded    /    " + e.route.Result().String()
			}
		}
	}
	if e.walk != nil {
		e.status = "Playing a copy    /    " + e.walkStatus()
	}
	if e.char.aud != nil {
		e.char.syncSpeech(false)
		e.status = e.auditionStatus()
	}
	e.follow()
	if quiet && !materialChanged && e.showMoved() {
		e.ticked()
		return
	}
	if materialChanged || e.sim != nil || e.script != nil || e.route != nil || e.walk != nil || e.char.aud != nil || e.play.Animations != nil || e.play.Scripts != nil || e.play.Graphs != nil && e.play.Graphs.Count > 0 {
		e.refresh(e.current().id)
		e.redraw()
	}
	e.ticked()
}

// showMoved is refresh and redraw after ticks that only moved objects. It
// reports whether that was enough.
func (e *studio) showMoved() bool {
	moved, ok := e.refreshMoved(e.view.moved[:0])
	e.view.moved = moved
	if !ok || !e.view.move(&e.session, moved) {
		return false
	}
	e.painted = image.Point{}
	return true
}

// fail shows an error in the status line.
func (e *studio) fail(err error) {
	e.status = err.Error()
	e.failed = e.status
	e.note(err)
	e.refuse(err)
}

func (e *studio) remember() {
	if err := e.checkpoint(); err != nil {
		e.status = "Session not recorded    /    " + err.Error()
	}
	if err := e.journalFailure(); err != nil {
		e.status = "Edits not recorded, retrying    /    " + err.Error()
	}
}

var directions = [3][2]platform.Key{{platform.KeyLeft, platform.KeyRight}, {platform.KeyPageDown, platform.KeyPageUp}, {platform.KeyUp, platform.KeyDown}}

func (e *studio) redraw() {
	e.painted = image.Point{}
	e.view.hidePlayIcons = e.bare()
	if err := e.view.sync(&e.session); err != nil {
		e.err = err
		e.view.w.App().RequestQuit()
	}
}
