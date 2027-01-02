//go:build agentapi

// Package agentapi is the engine's agent control plane (blueprint §10):
// the headless agent API v0 of M2. It serves the protocol of
// contracts/agent (JSON-RPC 2.0, one message per line) on a Unix socket
// with 0600 permissions or on any stream the composition root hands it
// (stdio), and cmd/mcp-bridge turns it into MCP tools for an agent.
//
// What it serves: help.guide; sessions with tokens, scopes and quotas;
// named worlds (edit:<doc>, ws:<id>, pie); schema.*; world.*; cmd.batch;
// viewport.describe and viewport.capture; sim.reset, sim.step,
// sim.run_until, sim.inject_input, sim.query, sim.snapshot, sim.restore and
// sim.state_hash; world.diagnostics, assets.duplicate and logs.tail.
// Every error carries a stable code from core's error
// policy.
//
// # Threads
//
// Each connection is served by one task of the plugin's TaskGroup, one
// request at a time. Everything that touches the App runs in a thunk
// through app.Do at the frame's safe point; the plugin never touches a
// world from a connection's goroutine. [Plugin.Driver] is a frame driver
// for a headless host that runs frames when a request is waiting and
// sleeps otherwise.
//
// # Worlds
//
// Entity storage comes from the world plugin through [Entities]: with a
// "world.store" provider in the App, each world's [world.Store] behind an
// adapter; without one, a stand-in store of the plugin's own (see
// [Config.Entities]).
//
// # Build tag
//
// Every file of the package is behind the agentapi build tag (blueprint
// §10, compile-time exclusion), and so is every file that imports it: a
// release build, without the tag, holds none of its symbols
// (internal/arch/agentapi_test.go). cmd/headless built with -tags agentapi hosts
// it.
package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Token is one agent's credential and the scopes it grants. Tokens are
// never logged.
type Token struct {
	AgentID string        `json:"agent_id"`
	Token   string        `json:"token"`
	Scopes  []agent.Scope `json:"scopes"`
}

// Config configures the plugin. The zero Config serves nothing until
// [Plugin.ServeConn] is called, and accepts no token.
type Config struct {
	PlayOnly bool // restrict live connections to play and session operations
	// SocketPath, if set, is the Unix socket to listen on. It is created
	// with 0600 permissions; a stale socket file is replaced.
	SocketPath string
	// Listener, if set, is served instead of SocketPath. The plugin closes
	// it at Shutdown.
	Listener net.Listener

	// Tokens are the accepted tokens.
	Tokens []Token
	// TokenFile, if set, is a JSON file {"tokens": [Token...]} read at
	// Init. On Unix it must not be readable by group or others.
	TokenFile string

	// Limits are the hard limits and per-session rates; a zero field takes
	// its default (see [DefaultLimits]).
	Limits agent.Limits
	// CaptureInterval sets the minimum time between new viewport draws
	// across sessions. Cache hits and text queries bypass it. Zero leaves
	// rendering unrestricted. Simulation never waits for the next draw.
	CaptureInterval time.Duration
	// ReadOnly refuses every method that changes a world (blueprint §10,
	// read-only toggle). See also [Plugin.SetReadOnly].
	ReadOnly bool
	// StepOnly pauses the App's clock at Init, so the only ticks are the
	// ones sim.step asks for. A headless agent host sets it: it is what
	// makes sim.* deterministic.
	StepOnly bool

	// PlayPace makes play.do run no faster than the game itself. A host with
	// a window sets it, so that a person can watch.
	PlayPace bool

	// PlaysDir is where play.save writes. Empty refuses it.
	PlaysDir string

	// Entities returns the entity storage of a new world. Nil uses the
	// world plugin's store, through the plugin's adapter, when a
	// "world.store" provider is present, and otherwise the plugin's
	// stand-in store, which it also installs as the world's command
	// target and state hash source.
	Entities func(w *core.World) (Entities, error)
	// Scene fills dst with what a capture of w draws: instances and the
	// sun (the view is the plugin's). Nil copies the instances and sun of
	// the last published frame packet ([gfx.Packets]).
	Scene func(w *core.World, ents Entities, dst *gfx.FramePacket) error
	// Bounds returns an entity's world-space bounding box for
	// viewport.describe. Nil uses the stand-in rule: the entity's first
	// vec3 field named "position" is the centre, and the vec3 field
	// "scale" of the same component, if any, is the full size (1 m
	// otherwise).
	Bounds func(w *core.World, ents Entities, id uuid.UUID) (lo, hi [3]float32, ok bool)
	// LocalBounds returns the box of an entity of the world store in its
	// own space, before its world transform: what it draws, such as its
	// mesh's bounds. It is used when Bounds is nil. Nil, or ok false,
	// uses the unit cube. [MeshBounds] and [SourceBounds] build one
	// from baked meshes.
	LocalBounds func(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool)

	// AssetRoot, if set, is the project's asset root (source files with
	// .meta sidecars, blueprint §11), for the assets methods.
	// Without it file operations are refused.
	AssetRoot string

	// Audit, if set, receives one JSON line per call, a CallRecord
	// (audit_hook.go): time, session, agent, method, world, code and
	// duration, and for a change its batch, revisions and counts.
	// Parameters are not written (they may hold a token).
	Audit io.Writer

	// OnCall, if set, receives a record of every answered call
	// (audit_hook.go), on the calling connection's goroutine.
	OnCall func(CallRecord)

	// Scenarios, if set, serves test.run and test.save with the project's
	// playtest scenarios.
	Scenarios *Scenarios
	// Farm, if set, serves sim.farm: one scenario over many seeds.
	Farm *Farm
	// Audio, if set, serves audio.listen and audio.clip.
	Audio *Audio

	// ReloadScene, if set, reloads the clean document d, whose file now has
	// the SHA-256 digest, for scene.reload. The digest is the old one if only
	// a prefab in the scene changed. A host with a view of the
	// document sets it, to refuse with [checkout.ErrBusy] while the human
	// is in the middle of an edit and to refresh the view afterwards. Nil
	// uses [document.Document.InspectExternal], which the hook must end in
	// too. It runs on the App goroutine.
	ReloadScene func(d *document.Document, digest [32]byte) error
	// ReloadAssets, if set, serves assets.reload: it imports the sources at
	// paths (slash-separated, below AssetRoot, sorted) again, invalidates
	// what was loaded from them and returns the GUIDs it invalidated. It
	// runs on the calling connection's goroutine, one call at a time, so it
	// must be safe beside the App goroutine. An error leaves the loaded
	// assets as they were.
	ReloadAssets func(ctx context.Context, paths []string) ([]uuid.UUID, error)
	// WatchFiles, if set, returns a watcher of the asset root for
	// files.changes and files.history. It calls changed, one call at a time,
	// with the slash-separated paths below root that may have changed.
	WatchFiles func(root string, changed func(ctx context.Context, paths []string)) FileWatcher
	// FileHistory, if set, is a folder that keeps the contents of the files
	// WatchFiles reports, for files.read and files.restore, across restarts.
	// It starts as a copy of the asset root. Inside the asset root it needs
	// a hidden folder.
	FileHistory string

	// PrefabRoot, if set, returns the root entity of the prefab instance
	// an entity of w belongs to, for the prefab_root of capture boxes.
	PrefabRoot func(w *core.World, id uuid.UUID) (uuid.UUID, bool)
	// HumanSelection, if set, returns what the human has selected in w,
	// the primary entity first, for selection.get. It is called on the
	// App goroutine.
	HumanSelection func(w *core.World) []uuid.UUID
	// Screen, if set, draws UI screen files over captures: the file at path
	// (slash-separated, inside the project, ending in .screen) in a picture
	// of width by height pixels, transparent where the world shows. A
	// mistake in the file is an error, which the agent reads. It runs on the
	// calling connection's goroutine, so it must be safe beside the App's.
	Screen func(ctx context.Context, path string, width, height int) (*image.RGBA, error)
	// Logger receives the plugin's messages; nil discards them. The
	// plugin masks its tokens, and token-shaped strings, in every message
	// before Logger sees it (core.NewRedactHandler).
	Logger *slog.Logger
	// Logs is the ring buffer logs.tail serves: the host feeds it from
	// its root logger (see core.LogRing), so it holds the engine's
	// records and not only the plugin's. Nil keeps a ring of the
	// plugin's own messages.
	Logs *core.LogRing
	// Now is the wall clock for quotas and idempotency keys; nil means
	// time.Now. The simulation never sees it.
	Now func() time.Time
}

// DefaultLimits returns the limits a zero [Config.Limits] field takes.
func DefaultLimits() agent.Limits {
	return agent.Limits{
		MaxRequestBytes:   8 << 20,
		MaxResponseBytes:  4 << 20,
		MaxBatchCommands:  core.MaxBatchCommands,
		MaxTreePage:       256,
		MaxDiffChanges:    4096,
		MaxCaptureWidth:   1920,
		MaxCaptureHeight:  1080,
		MaxStepTicks:      36_000,
		MaxInjectEvents:   1024,
		MaxSnapshots:      8,
		MaxPredicateTerms: 64,
		MaxWorkspaces:     1,
		MaxPlayWorlds:     1,
		RequestTimeoutMS:  60_000,
		MaxLogRecords:     500,
		MaxFarmSeeds:      1024,
		MaxJobs:           2,
		JobTimeoutMS:      30 * 60_000,
		Calls:             agent.Rate{PerSecond: 200, Burst: 400},
		Commands:          agent.Rate{PerSecond: 50_000, Burst: 200_000},
		Entities:          agent.Rate{PerSecond: 10_000, Burst: 50_000},
		CapturePixels:     agent.Rate{PerSecond: 4_000_000, Burst: 1920 * 1080 * 4},
		Ticks:             agent.Rate{PerSecond: 100_000, Burst: 360_000},
	}
}

// withDefaults fills the zero fields of l.
func withDefaults(l agent.Limits) agent.Limits {
	d := DefaultLimits()
	pick := func(v *int, def int) {
		if *v <= 0 {
			*v = def
		}
	}
	pick(&l.MaxRequestBytes, d.MaxRequestBytes)
	pick(&l.MaxResponseBytes, d.MaxResponseBytes)
	pick(&l.MaxBatchCommands, d.MaxBatchCommands)
	l.MaxBatchCommands = min(l.MaxBatchCommands, core.MaxBatchCommands)
	pick(&l.MaxTreePage, d.MaxTreePage)
	pick(&l.MaxDiffChanges, d.MaxDiffChanges)
	pick(&l.MaxCaptureWidth, d.MaxCaptureWidth)
	pick(&l.MaxCaptureHeight, d.MaxCaptureHeight)
	pick(&l.MaxStepTicks, d.MaxStepTicks)
	pick(&l.MaxInjectEvents, d.MaxInjectEvents)
	pick(&l.MaxSnapshots, d.MaxSnapshots)
	pick(&l.MaxPredicateTerms, d.MaxPredicateTerms)
	pick(&l.MaxWorkspaces, d.MaxWorkspaces)
	pick(&l.MaxPlayWorlds, d.MaxPlayWorlds)
	pick(&l.MaxLogRecords, d.MaxLogRecords)
	pick(&l.MaxFarmSeeds, d.MaxFarmSeeds)
	pick(&l.MaxJobs, d.MaxJobs)
	if l.JobTimeoutMS <= 0 {
		l.JobTimeoutMS = d.JobTimeoutMS
	}
	if l.RequestTimeoutMS <= 0 {
		l.RequestTimeoutMS = d.RequestTimeoutMS
	}
	rate := func(r *agent.Rate, def agent.Rate) {
		if r.PerSecond <= 0 || r.Burst <= 0 {
			*r = def
		}
	}
	rate(&l.Calls, d.Calls)
	rate(&l.Commands, d.Commands)
	rate(&l.Entities, d.Entities)
	rate(&l.CapturePixels, d.CapturePixels)
	rate(&l.Ticks, d.Ticks)
	return l
}

// Plugin is the agent API server. It provides [agent.Capability] and
// orders itself after the renderer and world storage when they are
// present.
type Plugin struct {
	assetFiles sync.Mutex
	assetItems browser.Lister          // for catalog, under assetFiles
	assetPages assetPages              // for assets.list, under assetFiles
	assetGUIDs browser.Memo[uuid.UUID] // for indexAssets, under assetFiles
	core.BasePlugin
	roots       prefabRoots // viewport_grounded.go
	cfg         Config
	limits      agent.Limits
	nextCapture time.Time // App goroutine only
	// useStore is set by Build: worlds use the world store's adapter.
	useStore bool
	now      func() time.Time
	log      *slog.Logger
	// logs is the ring logs.tail serves; secrets are the strings it and
	// the logger mask: every token. Both are set by Init.
	logs    *core.LogRing
	secrets []string

	app      *core.App
	group    *core.TaskGroup
	listener net.Listener
	epoch    string
	wake     chan struct{}
	readOnly atomic.Bool
	schema   atomic.Value // string: the schema epoch
	// assetEpoch counts the asset registry's events (loads, reloads,
	// failures, unloads): part of the capture cache's key.
	assetEpoch   atomic.Uint64
	assetsCancel func()
	// presenceVersion counts changes to the sessions' presence
	// (presence.go).
	presenceVersion atomic.Uint64

	mu         sync.Mutex
	tokens     []Token
	sessions   map[uint32]*session
	nextSess   uint32
	leases     map[string]uint32       // edit world -> writer session
	ctl        controlState            // control.go
	sched      scheduler               // sched.go
	pingPong   map[string]*fieldWrites // pingpong.go, under mu
	maintained time.Time
	wsQuota    int64 // workspace memory quota; 0 is defaultWorkspaceQuota (sched.go)               // control.go: the last sweep, under mu
	idem       map[string]*idemEntry
	conns      map[*conn]struct{}
	inflight   int           // requests being served, under mu
	drained    chan struct{} // closed when inflight falls to 0 while Drain waits
	auditMu    sync.Mutex
	auditFail  bool           // the last write to Config.Audit failed, under auditMu
	planTokens document.Plans // plan.go; used on the App goroutine
	nextJob    atomic.Uint64  // jobs.go
	reloading  atomic.Bool    // reload.go: an assets.reload is running
	files      *fileLog       // files.go; nil if the host watches none
	play       playControl    // play.go; App goroutine only
	masked     inputMask      // sim.go; App goroutine only
	steps      []*stepWait    // sim.go: the calls that wait for ticks, in the order they asked; App goroutine only
	stepsEnd   uint64         // sim.go: the App tick that the ticks asked for by sim.* end at; App goroutine only
}

// NewPlugin returns the agent API plugin.
func NewPlugin(cfg Config) *Plugin {
	p := &Plugin{
		cfg:      cfg,
		limits:   withDefaults(cfg.Limits),
		now:      cfg.Now,
		log:      slog.New(slog.DiscardHandler),
		wake:     make(chan struct{}, 1),
		sessions: make(map[uint32]*session),
		leases:   make(map[string]uint32),
		idem:     make(map[string]*idemEntry),
		conns:    make(map[*conn]struct{}),
	}
	if p.now == nil {
		p.now = time.Now
	}
	if cfg.Logger != nil { // Init adds the tokens
		p.log = slog.New(core.NewRedactHandler(cfg.Logger.Handler()))
	}
	p.readOnly.Store(cfg.ReadOnly)
	p.schema.Store("")
	return p
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "agentapi" }

// Provides implements [core.Plugin].
func (*Plugin) Provides() []core.Capability { return []core.Capability{agent.Capability} }

// OptionalAfter implements [core.Plugin]: world hooks of the world store
// run before the plugin's, the renderer exists before captures, and the
// asset registry before the plugin subscribes to it.
func (*Plugin) OptionalAfter() []core.Capability {
	return []core.Capability{capWorldStore, gfx.CapRenderer, assets.CapAssets}
}

// Limits returns the limits in force.
func (p *Plugin) Limits() agent.Limits { return p.limits }

// SetReadOnly turns read-only mode on or off: every method that changes a
// world is refused with denied. Safe from any goroutine.
func (p *Plugin) SetReadOnly(on bool) { p.readOnly.Store(on) }

// Addr returns the address the plugin listens on, or nil.
func (p *Plugin) Addr() net.Addr {
	if p.listener == nil {
		return nil
	}
	return p.listener.Addr()
}

// capWorldStore is the world plugin's capability.
const capWorldStore = world.Capability

// Build registers the world hooks that attach the API's per-world state,
// and picks the entity storage: Config.Entities, else the world store's
// adapter when a world store is present, else the stand-in.
func (p *Plugin) Build(app *core.App) error {
	p.useStore = p.cfg.Entities == nil && app.HasCapability(capWorldStore)
	if err := errors.Join(
		app.AddSystem(core.FixedUpdate, core.System{Name: "agentapi.player", ReadsRes: core.Types(core.T[*core.InputSnapshot]()), Run: p.watchPlayer}),
		app.AddSystem(core.PreUpdate, core.System{Name: "agentapi.clock", Run: func(*core.SystemCtx) { p.holdClock() }}),
	); err != nil {
		return err
	}
	// Destroy takes a fork's simulation copy along with the fork, however
	// the fork goes: world.destroy, session.close or the idle sweep.
	return app.AddWorldHooks(core.WorldHooks{Owner: p.ID(), Create: p.attachWorld,
		Destroy: func(w *core.World) error {
			p.forgetPresence(w.Name())
			p.unmaskHardware(func(h inputHold) bool { return h.world == w.Name() })
			return dropForkSim(w)
		}})
}

// Init loads the tokens, pauses the clock in step-only mode, and starts
// listening.
func (p *Plugin) Init(app *core.App) error {
	p.app = app
	p.epoch = uuid.NewV7().String()
	p.schema.Store(fmt.Sprintf("%016x", app.Schemas().Hash()))
	tokens := append([]Token(nil), p.cfg.Tokens...)
	if p.cfg.TokenFile != "" {
		more, err := loadTokens(p.cfg.TokenFile)
		if err != nil {
			return err
		}
		tokens = append(tokens, more...)
	}
	for _, t := range tokens {
		if t.AgentID == "" || len(t.Token) < 16 {
			return fmt.Errorf("agentapi: a token needs an agent ID and at least 16 characters")
		}
		for _, s := range t.Scopes {
			if !s.Valid() {
				return fmt.Errorf("agentapi: token of agent %q has unknown scope %q", t.AgentID, s)
			}
		}
	}
	p.tokens = tokens
	p.installLogger()
	if p.cfg.StepOnly {
		app.Clock().SetPaused(true)
	}
	p.group = core.NewTaskGroup(context.Background(), "agentapi", func(e *core.TaskError) {
		p.log.Error("agentapi: task failed", "err", e)
	})
	if err := p.startFiles(); err != nil {
		_ = p.group.Shutdown(time.Second)
		_ = p.files.close()
		return err
	}
	l := p.cfg.Listener
	if l == nil && p.cfg.SocketPath != "" {
		var err error
		if l, err = listenUnix(p.cfg.SocketPath); err != nil {
			_ = p.group.Shutdown(time.Second)
			return err
		}
	}
	if l != nil {
		p.listener = l
		if err := p.group.Go("accept", p.accept); err != nil {
			_ = l.Close()
			_ = p.group.Shutdown(time.Second)
			return err
		}
	}
	if reg, ok := app.Resource[assets.Registry](); ok && reg != nil {
		p.assetsCancel = reg.Subscribe(func(assets.Event) { p.assetEpoch.Add(1) })
	}
	return nil
}

// installLogger wraps the plugin's logger so that no token reaches a log
// (blueprint §10, §15.9: tokens are never logged). A session token is any
// string of 16 or more characters, which detection by shape cannot
// catch, so every token is passed to the redact handler as a known
// secret. Tokens are fixed at Init, and so is that set. Without a ring
// from the host, the plugin's own messages go to
// a ring of its own as well, for logs.tail.
func (p *Plugin) installLogger() {
	p.secrets = make([]string, 0, len(p.tokens))
	for _, t := range p.tokens {
		p.secrets = append(p.secrets, t.Token)
	}
	var h slog.Handler = slog.DiscardHandler
	if p.cfg.Logger != nil {
		h = p.cfg.Logger.Handler()
	}
	p.logs = p.cfg.Logs
	if p.logs == nil {
		p.logs = core.NewLogRing(0, 0, slog.LevelInfo)
		h = slog.NewMultiHandler(h, p.logs.Handler())
	}
	p.log = slog.New(core.NewRedactHandler(h, p.secrets...))
}

// Drain implements [core.Drainer]: the App has closed its request queue,
// so every call waiting in app.Do has been released with restarting; Drain
// waits until those answers are written, before Shutdown closes the
// connections, so an agent learns why its call ended. At the shutdown
// timeout it gives up quietly: a client that stopped reading must not
// fail the App's shutdown.
func (p *Plugin) Drain(ctx context.Context, _ *core.App) error {
	p.files.release()
	p.mu.Lock()
	if p.inflight == 0 {
		p.mu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	p.drained = ch
	p.mu.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
		p.log.Warn("agentapi: shutting down with unanswered requests")
	}
	return nil
}

// requestStarted and requestDone count the requests being served, for
// Drain.
func (p *Plugin) requestStarted() {
	p.mu.Lock()
	p.inflight++
	p.mu.Unlock()
}

func (p *Plugin) requestDone() {
	p.mu.Lock()
	p.inflight--
	if p.inflight == 0 && p.drained != nil {
		close(p.drained)
		p.drained = nil
	}
	p.mu.Unlock()
}

// Shutdown stops listening, closes every connection and waits for the
// connection tasks. Requests waiting in app.Do were already released by
// the App with restarting.
func (p *Plugin) Shutdown(*core.App) error {
	var errs []error
	if p.assetsCancel != nil {
		p.assetsCancel()
		p.assetsCancel = nil
	}
	if p.listener != nil {
		if err := p.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}
	p.mu.Lock()
	for c := range p.conns {
		_ = c.rwc.Close()
	}
	p.mu.Unlock()
	if p.group != nil {
		errs = append(errs, p.group.Shutdown(5*time.Second), p.files.close())
	}
	return errors.Join(errs...)
}

// listenUnix listens on a Unix socket with 0600 permissions. A socket file
// left by a dead process is removed; a live one is an error.
func listenUnix(path string) (net.Listener, error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 && runtime.GOOS != "windows" {
			return nil, fmt.Errorf("agentapi: %s exists and is not a socket", path)
		}
		if c, err := net.DialTimeout("unix", path, 200*time.Millisecond); err == nil {
			_ = c.Close()
			return nil, fmt.Errorf("agentapi: %s is in use by a running server", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("agentapi: remove stale socket: %w", err)
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("agentapi: listen: %w", err)
	}
	// The socket is created with the process umask; tighten it at once.
	// Put the socket in a 0700 directory to close the window between bind
	// and chmod.
	if err := os.Chmod(path, 0o600); err != nil && runtime.GOOS != "windows" {
		_ = l.Close()
		return nil, fmt.Errorf("agentapi: chmod socket: %w", err)
	}
	return l, nil
}

// loadTokens reads a token file, refusing one that others may read.
func loadTokens(path string) ([]Token, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("agentapi: token file: %w", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("agentapi: token file %s has mode %v; it must be 0600", path, fi.Mode().Perm())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("agentapi: token file: %w", err)
	}
	var f struct {
		Tokens []Token `json:"tokens"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("agentapi: token file %s: malformed JSON", path)
	}
	return f.Tokens, nil
}

// accept serves the listener until it is closed.
func (p *Plugin) accept(ctx context.Context) error {
	for {
		c, err := p.listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		if err := p.ServeConn(c); err != nil {
			_ = c.Close()
			return nil // the group is closed: shutting down
		}
	}
}

// ServeConn serves one connection, such as stdio or one end of a pipe, in
// a task of the plugin's group, until it is closed or the plugin shuts
// down. It may be called from Init onwards.
func (p *Plugin) ServeConn(rwc io.ReadWriteCloser) error {
	if p.group == nil {
		return fmt.Errorf("%w: agentapi: ServeConn before Init", core.ErrLifecycle)
	}
	c := &conn{p: p, rwc: rwc}
	p.mu.Lock()
	p.conns[c] = struct{}{}
	p.mu.Unlock()
	err := p.group.Go("conn", func(ctx context.Context) error {
		defer func() {
			p.mu.Lock()
			delete(p.conns, c)
			p.mu.Unlock()
			_ = rwc.Close()
		}()
		c.serve(ctx)
		return nil
	})
	if err != nil {
		p.mu.Lock()
		delete(p.conns, c)
		p.mu.Unlock()
	}
	return err
}

// Driver returns a frame driver for a headless host: it runs a frame at
// once when a request is waiting or requested ticks remain, and otherwise
// waits up to idle (zero means 5 ms) before the next one. Each frame is
// given the real time since the previous one; with [Config.StepOnly] the
// clock is paused and only sim.step makes ticks.
func (p *Plugin) Driver(idle time.Duration) core.FrameDriver {
	if idle <= 0 {
		idle = 5 * time.Millisecond
	}
	return &driver{p: p, idle: idle}
}

type driver struct {
	p    *Plugin
	idle time.Duration
}

// Drive implements [core.FrameDriver].
func (d *driver) Drive(ctx context.Context, app *core.App) error {
	timer := time.NewTimer(d.idle)
	defer timer.Stop()
	last := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if app.QuitRequested() {
			return nil
		}
		now := time.Now()
		if err := app.Frame(now.Sub(last)); err != nil {
			return err
		}
		last = now
		if app.Clock().RequestedTicks() > 0 {
			continue
		}
		timer.Reset(d.idle)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.p.wake:
		case <-timer.C:
		}
	}
}

// do runs fn at the App's safe point through app.Do, after waking the
// driver, and maps the queue's errors to codes.
func (p *Plugin) do(ctx context.Context, fn func() error) error {
	select {
	case p.wake <- struct{}{}:
	default:
	}
	err := p.runScheduled(ctx, fn) // sched.go
	switch {
	case err == nil:
		return nil
	case errors.Is(err, core.ErrDoQueueClosed):
		return &apiError{code: core.CodeRestarting, msg: "the engine is shutting down; reconnect"}
	case errors.Is(err, core.ErrDoQueueFull):
		return &apiError{code: core.CodeBusy, msg: "the engine's request queue is full", retry: 10 * time.Millisecond}
	case errors.Is(err, context.DeadlineExceeded):
		return &apiError{code: core.CodeQuota, msg: "the request passed its deadline; ask for less"}
	case errors.Is(err, context.Canceled):
		return &apiError{code: core.CodeRestarting, msg: "the server is shutting down"}
	}
	return err
}
