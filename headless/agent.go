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
// agent_stub.go and arch_agentapi_test.go.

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
	"syscall"

	"github.com/trogonengine/agents/agentapi"
	"github.com/trogonengine/assets"
	"github.com/trogonengine/core"
	contractassets "github.com/trogonengine/core/contracts/assets"
	"github.com/trogonengine/core/contracts/world"
	worldplugin "github.com/trogonengine/core/world"
	"github.com/trogonengine/physics"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/testscene"
)

// agentFlags are the agent API host's flags.
type agentFlags struct {
	socket    *string
	tokenFile *string
	assetDir  *string
	assetRoot *string
	audit     *string
	readOnly  *bool
}

// addAgentFlags registers the host's flags on fs.
func addAgentFlags(fs *flag.FlagSet) *agentFlags {
	return &agentFlags{
		socket:    fs.String("agent-socket", "", "serve the agent API on this Unix socket (0600) until SIGINT or SIGTERM, instead of rendering an image"),
		tokenFile: fs.String("token-file", "", "with -agent-socket: the agent token file (0600), {\"tokens\": [{\"agent_id\", \"token\", \"scopes\"}]}"),
		assetDir:  fs.String("agent-assets", "", "with -agent-socket: a directory of baked assets (<guid>.g3b); default the built-in test scene's meshes"),
		assetRoot: fs.String("agent-asset-root", "", "with -agent-socket: root for asset file operations and reference checks, including scenes"),
		audit:     fs.String("agent-audit", "", "with -agent-socket: append the audit log (one JSON line per call) to this file, or to rotating segments in this directory (ending in /, or existing)"),
		readOnly:  fs.Bool("agent-read-only", false, "with -agent-socket: refuse every call that changes a world"),
	}
}

// enabled reports whether the agent API host was asked for.
func (a *agentFlags) enabled() bool { return *a.socket != "" }

// serve runs the agent API host until a signal arrives.
func (a *agentFlags) serve(o Options) error {
	if *a.tokenFile == "" {
		return errors.New("-agent-socket needs -token-file")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	h, err := startAgentHost(o, agentHostConfig{Socket: *a.socket, TokenFile: *a.tokenFile, AssetDir: *a.assetDir,
		AssetRoot: *a.assetRoot, AuditFile: *a.audit, ReadOnly: *a.readOnly})
	if err != nil {
		return err
	}
	fmt.Printf("agent API: listening on %s\n", *a.socket)
	return h.run(ctx)
}

// agentHostConfig configures [startAgentHost].
type agentHostConfig struct {
	Socket, TokenFile string
	// AssetDir, if set, is a directory of baked assets; otherwise the
	// test scene's meshes are served from memory.
	AssetDir string
	// AssetRoot, if set, is the source tree for assets methods.
	AssetRoot string
	// AuditFile, if set, receives the audit log, appended.
	AuditFile string
	ReadOnly  bool
}

// agentHost is a started App serving the agent API.
type agentHost struct {
	app     *core.App
	api     *agentapi.Plugin
	closers []io.Closer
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
	logs := core.NewLogRing(0, 0, slog.LevelInfo)
	var out slog.Handler = slog.DiscardHandler
	if o.Logger != nil {
		out = o.Logger.Handler()
	}
	o.Logger = slog.New(core.NewRedactHandler(slog.NewMultiHandler(out, logs.Handler())))
	plugins := []core.Plugin{DevicePlugin(o), render.NewPlugin(render.Config{Logger: o.Logger, AntiAliasing: o.AntiAliasing})}
	if src != nil {
		plugins = append(plugins, worldplugin.New(), assets.NewPlugin(assets.Config{Source: src}),
			scenerender.New(scenerender.Config{Width: uint32(o.Width), Height: uint32(o.Height)}))
	} else {
		more, err := WorldPlugins(o)
		if err != nil {
			return nil, err
		}
		plugins = append(plugins, more...)
	}
	// viewport.describe boxes each entity by the mesh it draws.
	meshes := o.WorldAssets
	if meshes == nil {
		meshes = testscene.Assets()
	}
	local, err := agentapi.MeshBounds(meshes)
	if err != nil {
		return nil, err
	}
	if project := o.LocalBounds; project != nil {
		mesh := local
		local = func(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool) {
			if lo, hi, ok = project(s, e); ok {
				return lo, hi, true
			}
			return mesh(s, e)
		}
	}
	h.api = agentapi.NewPlugin(agentapi.Config{SocketPath: cfg.Socket, TokenFile: cfg.TokenFile, StepOnly: true,
		ReadOnly: cfg.ReadOnly, AssetRoot: cfg.AssetRoot, Audit: audit, Logger: o.Logger, Logs: logs, LocalBounds: local,
		Scenarios: scenarios(o), Farm: farm(o), Screen: screens(o, cfg.AssetRoot)})
	h.app = core.NewApp(append(plugins, physics.New(), h.api)...)
	if err := h.app.Start(); err != nil {
		return nil, err
	}
	return h, nil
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
	err := h.api.Driver(0).Drive(ctx, h.app)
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
