// Package vibration plays controller vibration.
//
// Vibration is output only. Nothing here can be read back by the simulation,
// is part of a state hash or goes into a replay, and it runs on real time.
//
//	win := window.NewPlugin(window.Config{Vibration: true})
//	pads := vibration.NewPlugin(vibration.Config{})
//	app := core.NewApp(win, pads)
//	...
//	pads.Play(vibration.Effect{Strong: .8, Weak: .4, Duration: 200 * time.Millisecond})
package vibration

import (
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// SystemName is the PostUpdate system that runs the motors.
const SystemName = "vibration.mix"

const (
	// MaxDuration is the longest effect. Play a longer one again.
	MaxDuration = time.Minute
	// MaxEffects is how many effects can play at once.
	MaxEffects = 32

	// The motors are only ever started for this long and then started
	// again, so that they stop by themselves when the game hangs or dies.
	lease = 500 * time.Millisecond
)

// Effect is one vibration.
type Effect struct {
	// Strong is the heavy, slow motor and Weak the light, fast one, from 0
	// to 1. They are limited to that range.
	Strong, Weak float32
	// Duration is how long it lasts, at most [MaxDuration].
	Duration time.Duration
}

// ID names an effect that plays. The zero ID is none.
type ID uint64

// Config configures the plugin.
type Config struct {
	// Vibrator replaces the window's motors, for tests. nil uses the
	// window, if it has any.
	Vibrator platform.Vibrator
}

// Plugin mixes effects and runs the motors. Its methods may be called from any
// goroutine. Without a window that vibrates, they do nothing that shows.
type Plugin struct {
	core.BasePlugin
	out platform.Vibrator

	mu       sync.Mutex
	strength float32
	list     []playing
	next     ID

	paused       bool // as of the last frame
	strong, weak float32
	until        time.Duration // what is left of the lease
}

type playing struct {
	Effect
	id    ID
	left  time.Duration
	fresh bool // no frame has seen it yet
}

// NewPlugin returns the plugin, at full strength.
func NewPlugin(cfg Config) *Plugin { return &Plugin{out: cfg.Vibrator, strength: 1} }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "vibration" }

// OptionalAfter implements [core.Plugin].
func (*Plugin) OptionalAfter() []core.Capability { return []core.Capability{platform.CapWindow} }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	return app.AddSystem(core.PostUpdate, core.System{Name: SystemName, Run: func(ctx *core.SystemCtx) {
		p.step(ctx.Time().Delta, app.AppState() == core.AppActive, app.Clock().Paused())
	}})
}

// Init implements [core.Plugin].
func (p *Plugin) Init(app *core.App) error {
	if p.out == nil {
		w, _ := app.Resource[platform.Window]()
		p.out, _ = w.(platform.Vibrator)
	}
	return nil
}

// Shutdown stops the motors.
func (p *Plugin) Shutdown(*core.App) error {
	p.StopAll()
	p.step(0, false, false)
	return nil
}

// Play starts e. Effects do not add up: each motor follows the strongest one.
// It returns zero for an effect that cannot be felt, and when [MaxEffects]
// play already.
func (p *Plugin) Play(e Effect) ID {
	e.Strong, e.Weak, e.Duration = unit(e.Strong), unit(e.Weak), min(e.Duration, MaxDuration)
	p.mu.Lock()
	defer p.mu.Unlock()
	if e.Strong == 0 && e.Weak == 0 || e.Duration <= 0 || len(p.list) >= MaxEffects {
		return 0
	}
	p.next++
	p.list = append(p.list, playing{e, p.next, e.Duration, true})
	return p.next
}

// Stop ends an effect. An effect that has ended is ignored.
func (p *Plugin) Stop(id ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.keep(func(e *playing) bool { return e.id != id })
}

// StopAll ends every effect, as for a cut scene.
func (p *Plugin) StopAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = p.list[:0]
}

// SetStrength is the player's setting: a factor for every effect, from 0
// (off) to 1. It applies to the effects that play already.
func (p *Plugin) SetStrength(strength float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.strength = unit(strength)
}

// Strength returns the player's setting.
func (p *Plugin) Strength() float32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.strength
}

func (p *Plugin) keep(ok func(*playing) bool) {
	kept := p.list[:0]
	for i := range p.list {
		if ok(&p.list[i]) {
			kept = append(kept, p.list[i])
		}
	}
	p.list = kept
}

// step runs the motors for a frame of length dt.
func (p *Plugin) step(dt time.Duration, focused, paused bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case !focused:
		p.list = p.list[:0]
	case paused && !p.paused:
		// What plays belongs to the game. Effects that a menu starts from
		// here on, such as a sample of the strength, do play.
		p.list = p.list[:0]
	}
	p.paused = paused

	var strong, weak float32
	var longest time.Duration
	p.keep(func(e *playing) bool {
		if !e.fresh {
			e.left -= dt
		}
		e.fresh = false
		return e.left > 0
	})
	for i := range p.list {
		e := &p.list[i]
		strong, weak, longest = max(strong, e.Strong), max(weak, e.Weak), max(longest, e.left)
	}
	strong, weak = strong*p.strength, weak*p.strength
	p.until -= dt
	if p.out == nil {
		return
	}
	on := strong > 0 || weak > 0
	if strong != p.strong || weak != p.weak || on && p.until < lease/2 && p.until < longest {
		p.strong, p.weak, p.until = strong, weak, 0
		if on {
			p.until = min(lease, longest)
		}
		p.out.Vibrate(strong, weak, p.until)
	}
}

// unit limits v to 0 to 1, and NaN to 0.
func unit(v float32) float32 {
	if !(v > 0) {
		return 0
	}
	return min(v, 1)
}
