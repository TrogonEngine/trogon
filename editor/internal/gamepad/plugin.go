package gamepad

import (
	"context"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/core"
)

// SystemName is the PreUpdate system that feeds the pads into the App's
// input queue. A system that sets the app state must run before it.
const SystemName = "gamepad.poll"

// maxQueued bounds the events kept between two frames. A pad reports up to
// 1000 times a second, so only a frame of seconds, such as a load that
// blocks, reaches it.
const maxQueued = 1 << 14

// Source finds pads and reads them.
type Source interface {
	// Run reports pads to emit, from any goroutine but never from two at
	// once, until ctx ends. It returns nil where there are no pads to find.
	Run(ctx context.Context, emit func(Event)) error
}

// sampler is a [Source] whose pads have a state to look at instead of events
// to wait for. The plugin calls sample once a frame, so Run must not emit.
type sampler interface {
	sample(emit func(Event))
}

// Config configures the plugin. The zero Config is the default.
type Config struct {
	Logger *slog.Logger // nil discards
	// Mappings are extra mapping lines in SDL's format, which win over the
	// built-in ones, such as the value of SDL_GAMECONTROLLERCONFIG.
	Mappings string
	// Source replaces the system's pads, for tests.
	Source Source
}

// Plugin feeds the system's gamepads into [core.App.Input] as
// [core.DeviceGamepad].
type Plugin struct {
	core.BasePlugin
	cfg  Config
	log  *slog.Logger
	feed feeder // frame goroutine only

	sample func() // nil if the source sends events by itself

	mu       sync.Mutex
	queue    []Event
	spare    []Event
	overflow bool

	deadzone atomic.Uint32 // float32 bits
	family   atomic.Uint32
	count    atomic.Int32
	lost     atomic.Bool
}

// New returns the plugin.
func New(cfg Config) *Plugin {
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	db := BuiltinMappings()
	if cfg.Mappings != "" {
		if err := db.Add([]byte(cfg.Mappings)); err != nil {
			cfg.Logger.Warn("gamepad: some extra mappings were refused", "err", err)
		}
	}
	if cfg.Source == nil {
		cfg.Source = newSystemSource(cfg.Logger, func(d *Device) bool { return db.Find(d) != nil })
	}
	p := &Plugin{cfg: cfg, log: cfg.Logger}
	if s, ok := cfg.Source.(sampler); ok {
		emit := p.enqueue // once: a method value allocates
		p.sample = func() { s.sample(emit) }
	}
	p.SetDeadzone(DefaultDeadzone)
	p.feed = feeder{db: db, deadzone: DefaultDeadzone}
	return p
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "editor.gamepad" }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	p.feed.push = func(e core.InputEvent, at time.Time) { app.Input().PushAt(e, at) }
	return app.AddSystem(core.PreUpdate, core.System{
		Name: SystemName, Run: func(*core.SystemCtx) { p.poll(app) },
	})
}

// Init implements [core.Plugin]. A system without pads is not an error.
func (p *Plugin) Init(app *core.App) error {
	g, err := app.NewTaskGroup("editor.gamepad", nil)
	if err != nil {
		return err
	}
	return g.Go("source", func(ctx context.Context) error {
		if err := p.cfg.Source.Run(ctx, p.enqueue); err != nil && ctx.Err() == nil {
			p.log.Warn("gamepad: pads unavailable", "err", err)
		}
		return nil
	})
}

// TakeDisconnect reports, once, that the pad last used has gone away, not
// one that lay idle beside it. The game pauses on it. It is set before the frame's ticks run, so the first tick
// after the disconnect can act on it.
func (p *Plugin) TakeDisconnect() bool { return p.lost.Swap(false) }

// Family returns whose symbols the pad last used carries. It is safe to
// call from any goroutine.
func (p *Plugin) Family() Family { return Family(p.family.Load()) }

// Connected returns the number of pads in use. It is safe to call from any
// goroutine.
func (p *Plugin) Connected() int { return int(p.count.Load()) }

// SetDeadzone sets the radius of the sticks' dead zone, from 0 to 0.9. It
// is safe to call from any goroutine.
func (p *Plugin) SetDeadzone(radius float32) {
	if radius != radius {
		radius = DefaultDeadzone
	}
	p.deadzone.Store(math.Float32bits(min(max(radius, 0), maxDeadzone)))
}

func (p *Plugin) enqueue(e Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.queue) >= maxQueued && e.Kind == Changed {
		p.overflow = true
		return
	}
	p.queue = append(p.queue, e)
}

// poll runs on the frame, before its ticks.
func (p *Plugin) poll(app *core.App) {
	// The window driver reports the focus as the app state, before the
	// frame; a replay or a test sends only the focus event.
	p.step(app.AppState() == core.AppActive && app.Input().Snapshot().Focused())
}

func (p *Plugin) step(focused bool) {
	if p.sample != nil {
		p.sample()
	}
	p.mu.Lock()
	q, overflow := p.queue, p.overflow
	p.queue, p.overflow = p.spare[:0], false
	p.mu.Unlock()

	f := &p.feed
	f.deadzone = math.Float32frombits(p.deadzone.Load())
	f.setFocused(focused)
	for _, e := range q {
		switch e.Kind {
		case Connected:
			p.log.Info("gamepad: connected", "name", e.Device.Name, "class", Classify(e.Device).String(), "node", e.Device.Node, "mapped", f.db.Find(e.Device) != nil)
		case Disconnected:
			p.log.Info("gamepad: disconnected", "pad", e.Pad)
		}
		if f.handle(e) {
			p.lost.Store(true)
		}
	}
	if overflow {
		p.log.Warn("gamepad: events were dropped during a long frame")
		for _, d := range f.pads {
			f.handle(Event{Kind: Resynced, Pad: d.id})
		}
	}
	f.flush()
	if f.last != nil { // kept after the last pad is gone
		p.family.Store(uint32(f.last.family))
	}
	p.count.Store(int32(len(f.pads)))

	clear(q)
	p.mu.Lock()
	p.spare = q[:0]
	p.mu.Unlock()
}
