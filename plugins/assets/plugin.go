package assets

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/core"
)

// SystemApply is the PreUpdate system that swaps finished loads into
// their slots and delivers asset events.
const SystemApply = "assets.apply"

// Config configures the [Plugin].
type Config struct {
	// Source supplies baked bytes: a [DirSource] or [MemSource] in a
	// release build, the bake library's dev source in a dev build.
	// Required.
	Source Source
	// Registry tunes the registry; its Source field is ignored.
	Registry RegistryConfig
	// VRAMBudget is the VRAM budget in bytes; zero means none.
	VRAMBudget int64
	// ApplyBudget bounds the time SystemApply spends per frame; zero means
	// 1 ms. Loads left over wait for the next frame.
	ApplyBudget time.Duration
	// Watch turns on hot reload when Source is a [ChangeSource]: its
	// WatchRoot is watched and changed assets reload.
	Watch       bool
	WatchConfig WatchConfig
	// ShutdownTimeout bounds the wait for loader tasks; zero means 5 s.
	ShutdownTimeout time.Duration
	// Log receives errors; nil means slog.Default().
	Log *slog.Logger
}

// Plugin provides [assets.CapAssets]. Build stores the [assets.Registry]
// and [assets.VRAM] resources and adds [SystemApply] to PreUpdate; Init
// starts the loader tasks and, with Watch on, the file watcher; Shutdown
// cancels in-flight loads and stops them.
type Plugin struct {
	core.BasePlugin
	Config Config

	reg     *Registry
	group   *core.TaskGroup
	watcher *Watcher
	log     *slog.Logger
	// OnBatch, if set before Init, is called after each hot-reload batch
	// with the GUIDs it invalidated. Tests use it.
	OnBatch func(paths []string, guids []assets.GUID, err error)
}

// NewPlugin returns an asset plugin.
func NewPlugin(cfg Config) *Plugin { return &Plugin{Config: cfg} }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "assets" }

// Provides implements [core.Plugin].
func (*Plugin) Provides() []core.Capability { return []core.Capability{assets.CapAssets} }

// Build creates the registry and adds the apply system.
func (p *Plugin) Build(app *core.App) error {
	if p.Config.Source == nil {
		return errors.New("assets: Config.Source is nil")
	}
	p.log = p.Config.Log
	if p.log == nil {
		p.log = slog.Default()
	}
	rc := p.Config.Registry
	rc.Source = p.Config.Source
	if rc.Log == nil {
		rc.Log = p.log
	}
	r, err := NewRegistry(rc)
	if err != nil {
		return err
	}
	r.VRAM().SetBudget(p.Config.VRAMBudget)
	p.reg = r
	app.SetResource[assets.Registry](r)
	app.SetResource[assets.VRAM](r.VRAM())
	budget := p.Config.ApplyBudget
	if budget <= 0 {
		budget = time.Millisecond
	}
	return app.AddSystem(core.PreUpdate, core.System{
		Name:      SystemApply,
		WritesRes: core.Types(core.T[assets.Registry]()),
		Run:       func(*core.SystemCtx) { r.Apply(budget) },
	})
}

// Init starts the loader tasks and the watcher.
func (p *Plugin) Init(app *core.App) error {
	p.group = core.NewTaskGroup(context.Background(), "assets", func(e *core.TaskError) {
		p.log.Error("assets: task failed", "task", e.Task, "err", e.Err)
	})
	if err := p.reg.Start(p.group); err != nil {
		_ = p.group.Shutdown(p.shutdownTimeout())
		return err
	}
	cs, ok := p.Config.Source.(ChangeSource)
	if !p.Config.Watch || !ok {
		return nil
	}
	wc := p.Config.WatchConfig
	if wc.Log == nil {
		wc.Log = p.log
	}
	p.watcher = NewWatcher(cs.WatchRoot(), wc, func(ctx context.Context, paths []string) {
		guids, err := cs.Changed(ctx, paths)
		if err != nil {
			p.log.Error("assets: hot reload", "paths", paths, "err", err)
		}
		p.reg.Invalidate(guids)
		if p.OnBatch != nil {
			p.OnBatch(paths, guids, err)
		}
	})
	return core.Supervise(p.group, core.ServiceConfig{
		Name:   "watcher",
		Policy: core.Restart,
		OnRestart: func(attempt int, err error) {
			p.log.Warn("assets: watcher restarted", "attempt", attempt, "err", err)
		},
	}, p.watcher.Run)
}

func (p *Plugin) shutdownTimeout() time.Duration {
	if p.Config.ShutdownTimeout > 0 {
		return p.Config.ShutdownTimeout
	}
	return 5 * time.Second
}

// Shutdown stops the watcher and the loaders.
func (p *Plugin) Shutdown(app *core.App) error {
	app.RemoveResource[assets.Registry]()
	app.RemoveResource[assets.VRAM]()
	if p.reg != nil {
		p.reg.Close()
	}
	if p.group == nil {
		return nil
	}
	return p.group.Shutdown(p.shutdownTimeout())
}

// Registry returns the registry after Build.
func (p *Plugin) Registry() *Registry { return p.reg }

// Watcher returns the watcher after Init, or nil when not watching.
func (p *Plugin) Watcher() *Watcher { return p.watcher }
