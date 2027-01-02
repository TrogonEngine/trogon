//go:build agentapi

package headless

// The agent API host (blueprint §10: "Runs in cmd/headless from M2"). Built
// with -tags agentapi, headless serves the agent API on a Unix socket
// instead of rendering one image:
//
//	headless -backend software -agent-socket /run/god3/agent.sock -token-file ~/.god3/tokens.json
//
// The App holds the device, the renderer, the world store, an asset
// registry, the scene renderer and the agent API, driven by the API's
// frame driver in step-only mode: the simulation advances only when
// sim.step asks. It runs until SIGINT or SIGTERM. Agents reach it through
// cmd/mcp-bridge. A release build (no tag) has none of this; see
// agent_stub.go and internal/arch/agentapi_test.go.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	contractassets "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/simulation/physics"
)

// agentFlags are the agent API host's flags.
type agentFlags struct {
	flags       *flag.FlagSet
	lite        *bool
	fps         *int
	socket      *string
	tokenFile   *string
	assetDir    *string
	assetRoot   *string
	fileHistory *string
	audit       *string
	readOnly    *bool
}

// addAgentFlags registers the host's flags on fs.
func addAgentFlags(fs *flag.FlagSet) *agentFlags {
	return &agentFlags{
		flags:       fs,
		lite:        fs.Bool("agent-lite", false, "low-memory agent host without graphics unless -agent-fps is positive"),
		fps:         fs.Int("agent-fps", 0, "enable on-demand agent thumbnails at 1 to 5 FPS (implies -agent-lite)"),
		socket:      fs.String("agent-socket", "", "serve the agent API on this Unix socket (0600) until SIGINT or SIGTERM, instead of rendering an image"),
		tokenFile:   fs.String("token-file", "", "with -agent-socket: the agent token file (0600), {\"tokens\": [{\"agent_id\", \"token\", \"scopes\"}]}"),
		assetDir:    fs.String("agent-assets", "", "with -agent-socket: a directory of baked assets (<guid>.g3b); default the built-in test scene's meshes"),
		assetRoot:   fs.String("agent-asset-root", "", "with -agent-socket: root for asset file operations and reference checks, including scenes"),
		fileHistory: fs.String("agent-file-history", "", "with -agent-asset-root: folder that keeps older versions of its files, so agents can roll them back; starts as a copy of them"),
		audit:       fs.String("agent-audit", "", "with -agent-socket: append the audit log (one JSON line per call) to this file, or to rotating segments in this directory (ending in /, or existing)"),
		readOnly:    fs.Bool("agent-read-only", false, "with -agent-socket: refuse every call that changes a world"),
	}
}

// enabled reports whether the agent API host was asked for.
func (a *agentFlags) enabled() bool { return *a.socket != "" || *a.lite || *a.fps != 0 }

// serve runs the agent API host until a signal arrives.
func (a *agentFlags) serve(o Options) error {
	if *a.socket == "" {
		return errors.New("agent mode needs -agent-socket")
	}
	if *a.fps < 0 || *a.fps > 5 {
		return errors.New("-agent-fps must be between 0 and 5")
	}
	if *a.fps > 0 {
		specified := false
		a.flags.Visit(func(f *flag.Flag) {
			if f.Name == "backend" {
				specified = true
			}
		})
		if !specified {
			o.Backend = gfx.BackendSoftware
		}
		if err := checkBackend(o.Backend); err != nil {
			return err
		}
		if o.Backend == gfx.BackendNull {
			return errors.New("-agent-fps needs a rendering backend")
		}
	}
	if *a.tokenFile == "" {
		return errors.New("-agent-socket needs -token-file")
	}
	if *a.fileHistory != "" && *a.assetRoot == "" {
		return errors.New("-agent-file-history needs -agent-asset-root")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	h, err := startAgentHost(o, agentHostConfig{Socket: *a.socket, TokenFile: *a.tokenFile, AssetDir: *a.assetDir,
		AssetRoot: *a.assetRoot, FileHistory: *a.fileHistory, AuditFile: *a.audit, ReadOnly: *a.readOnly, Lite: *a.lite || *a.fps > 0, FPS: *a.fps})
	if err != nil {
		return err
	}
	fmt.Printf("agent API: listening on %s\n", *a.socket)
	return h.run(ctx)
}

// agentHostConfig configures [startAgentHost].
type agentHostConfig struct {
	Socket, TokenFile string
	Lite              bool
	FPS               int
	// AssetDir, if set, is a directory of baked assets; otherwise the
	// test scene's meshes are served from memory.
	AssetDir string
	// AssetRoot, if set, is the source tree for assets methods.
	AssetRoot string
	// FileHistory, if set, keeps older versions of AssetRoot's files.
	FileHistory string
	// AuditFile, if set, receives the audit log, appended.
	AuditFile string
	ReadOnly  bool
}

// agentHost is a started App serving the agent API.
type agentHost struct {
	app     *core.App
	api     *agentapi.Plugin
	closers []io.Closer
	idle    time.Duration
}

// startAgentHost builds and starts the App: device, renderer, world store,
// assets, scene renderer and the agent API listening on the socket.
func startAgentHost(o Options, cfg agentHostConfig) (host *agentHost, err error) {
	// Keep the resources reachable for cleanup even when returning a nil host.
	h := &agentHost{}
	defer func() {
		if err != nil {
			h.closeAll()
		}
	}()
	var src assets.Source
	if cfg.AssetDir != "" {
		ds, err := assets.OpenDirSource(cfg.AssetDir, contractassets.DefaultLimits())
		if err != nil {
			return nil, err
		}
		h.closers = append(h.closers, ds)
		src = ds
	}
	var audit io.Writer
	if cfg.AuditFile != "" {
		f, err := openAudit(cfg.AuditFile)
		if err != nil {
			return nil, err
		}
		h.closers = append(h.closers, f)
		audit = f
	}
	// Every plugin logs into the ring logs.tail serves as well as to the
	// host's logger, under the redact handler, so a secret is masked
	// before the ring keeps it. The agent API also masks its tokens,
	// which only it knows (agentapi.Config.Logger).
	var records, logBytes int
	limits := agentapi.DefaultLimits()
	var interval time.Duration
	if cfg.Lite {
		h.idle = 100 * time.Millisecond
		records, logBytes = 128, 128<<10
		limits.MaxLogRecords = records
		limits.MaxJobs, limits.MaxSnapshots = 1, 2
		if cfg.FPS > 0 {
			interval = time.Second / time.Duration(cfg.FPS)
			limits.MaxCaptureWidth, limits.MaxCaptureHeight = 320, 180
		}
	}
	logs := core.NewLogRing(records, logBytes, slog.LevelInfo)
	var out slog.Handler = slog.DiscardHandler
	if o.Logger != nil {
		out = o.Logger.Handler()
	}
	o.Logger = slog.New(core.NewRedactHandler(slog.NewMultiHandler(out, logs.Handler())))
	if src == nil {
		meshes := o.WorldAssets
		if meshes == nil {
			meshes = shapes.Assets()
		}
		src, err = memorySource(meshes)
		if err != nil {
			return nil, err
		}
	}
	// viewport.describe boxes each entity by the mesh it draws.
	local := agentapi.SourceBounds(src.Open)
	if project := o.LocalBounds; project != nil {
		mesh := local
		local = func(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool) {
			if lo, hi, ok = project(s, e); ok {
				return lo, hi, true
			}
			return mesh(s, e)
		}
	}
	h.api = agentapi.NewPlugin(agentapi.Config{SocketPath: cfg.Socket, TokenFile: cfg.TokenFile, StepOnly: true, Limits: limits, CaptureInterval: interval,
		ReadOnly: cfg.ReadOnly, AssetRoot: cfg.AssetRoot, Audit: audit, Logger: o.Logger, Logs: logs, LocalBounds: local,
		Scenarios: scenarios(o), Farm: farm(o), Audio: sound(o), Screen: screens(o, cfg.AssetRoot), WatchFiles: watchFiles(o.Logger), FileHistory: cfg.FileHistory})
	plugins := slices.DeleteFunc(append(agentPlugins(o, cfg, src), physics.NewPlugin()), func(p core.Plugin) bool {
		// The project may set one of these up in its own way.
		return slices.ContainsFunc(o.Plugins, func(own core.Plugin) bool { return own.ID() == p.ID() })
	})
	h.app = core.NewApp(append(append(plugins, o.Plugins...), h.api)...)
	if err := trogon.ParallelSystems(h.app, o.SystemWorkers); err != nil {
		return nil, err
	}
	if err := h.app.Start(); err != nil {
		return nil, err
	}
	return h, nil
}

// sceneSchema keeps mesh, light and camera components available to
// workspace edits and viewport.describe without a graphics device.
type sceneSchema struct{ core.BasePlugin }

func (sceneSchema) ID() string                  { return "headless.scene-schema" }
func (sceneSchema) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (sceneSchema) Build(app *core.App) error   { return scenerender.RegisterComponents(app) }

func agentPlugins(o Options, cfg agentHostConfig, src assets.Source) []core.Plugin {
	registry := assets.Config{Source: src}
	if cfg.Lite {
		registry.Registry.Loaders = 1
	}
	data := []core.Plugin{store.NewPlugin(), assets.NewPlugin(registry)}
	if cfg.Lite && cfg.FPS == 0 {
		return append(data, sceneSchema{})
	}

	// The same renderer options as RenderScene: -vram-mib and -no-occlusion
	// hold in agent mode too.
	rc := render.Config{Logger: o.Logger, AntiAliasing: o.AntiAliasing, ResolutionScale: o.ResolutionScale, TargetBucket: o.TargetBucket,
		VRAMBudget: o.VRAMBudget, NoOcclusionCulling: o.NoOcclusion, ShadowSize: o.ShadowSize}
	view := scenerender.Config{Width: uint32(o.Width), Height: uint32(o.Height)}
	if cfg.Lite {
		// Keep one small offscreen target and let capture requests drive it.
		view = scenerender.Config{OnDemand: true}
		rc.AntiAliasing = render.AAOff
		rc.ResolutionScale = .5
		rc.FramesInFlight = 1
		rc.ShadowSize, rc.Cascades, rc.ProbeSize = 128, 1, 16
		rc.TargetBucket = 32
		rc.NoBackgroundPrewarm = true
		rc.VRAMBudget = o.VRAMBudget
		if rc.VRAMBudget == 0 {
			rc.VRAMBudget = 64 << 20
		}
	}
	plugins := []core.Plugin{DevicePlugin(o), render.NewPlugin(rc)}
	return append(append(plugins, data...), scenerender.NewPlugin(view))
}

// watchFiles watches the asset root for files.changes and files.history.
func watchFiles(log *slog.Logger) func(string, func(context.Context, []string)) agentapi.FileWatcher {
	return func(root string, changed func(context.Context, []string)) agentapi.FileWatcher {
		return assets.NewWatcher(root, assets.WatchConfig{Log: log}, changed)
	}
}

// screens serves the screen parameter of viewport.capture, or is nil.
func screens(o Options, project string) func(context.Context, string, int, int) (*image.RGBA, error) {
	if o.Screen == nil || project == "" {
		return nil
	}
	return func(ctx context.Context, name string, width, height int) (*image.RGBA, error) {
		root, err := os.OpenRoot(project)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		return o.Screen(ctx, root.FS(), name, width, height)
	}
}

// run drives frames until ctx ends or the App asks to quit, then shuts
// the App down.
func (h *agentHost) run(ctx context.Context) error {
	err := h.api.Driver(h.idle).Drive(ctx, h.app)
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	err = errors.Join(err, h.app.Shutdown())
	h.closeAll()
	return err
}

func (h *agentHost) closeAll() {
	for _, c := range h.closers {
		_ = c.Close()
	}
	h.closers = nil
}
