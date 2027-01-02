package vibration

import (
	"math"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// motors is a controller that remembers what it was told.
type motors struct {
	strong, weak float32
	left         time.Duration
	calls        int
}

func (m *motors) Vibrate(strong, weak float32, d time.Duration) {
	m.strong, m.weak, m.left = strong, weak, d
	m.calls++
}

const frame = 10 * time.Millisecond

type rig struct {
	*testing.T
	*Plugin
	m               motors
	unfocused, held bool
}

func newRig(t *testing.T) *rig {
	r := &rig{T: t}
	r.Plugin = NewPlugin(Config{Vibrator: &r.m})
	return r
}

// frames runs the game, and the motors stop by themselves as real ones do.
func (r *rig) frames(n int) {
	for range n {
		if r.m.left -= frame; r.m.left <= 0 {
			r.m.strong, r.m.weak = 0, 0
		}
		r.step(frame, !r.unfocused, r.held)
	}
}

func (r *rig) want(what string, strong, weak float32) {
	r.Helper()
	if r.m.strong != strong || r.m.weak != weak {
		r.Errorf("%s: the motors run at %g and %g, want %g and %g", what, r.m.strong, r.m.weak, strong, weak)
	}
}

func TestMix(t *testing.T) {
	r := newRig(t)
	r.Play(Effect{Strong: .25, Weak: .75, Duration: 5 * frame})
	long := r.Play(Effect{Strong: .5, Duration: 10 * frame})
	r.frames(1)
	r.want("both", .5, .75)
	r.frames(4)
	r.want("last frame of the first", .5, .75)
	r.frames(1)
	r.want("the second alone", .5, 0)
	r.SetStrength(.5)
	r.frames(1)
	r.want("half strength", .25, 0)
	r.SetStrength(0)
	r.frames(1)
	r.want("off", 0, 0)
	r.SetStrength(1)
	r.frames(1)
	r.want("on again", .5, 0)
	r.Stop(long)
	r.frames(1)
	r.want("stopped", 0, 0)
	calls := r.m.calls
	r.frames(100)
	if r.m.calls != calls {
		t.Errorf("%d calls while nothing plays", r.m.calls-calls)
	}
}

// A long effect must not have gaps, although the motors are never started for
// longer than the lease.
func TestLongEffect(t *testing.T) {
	r := newRig(t)
	r.Play(Effect{Strong: 1, Duration: 3 * time.Second})
	for i := range 300 {
		r.frames(1)
		if r.m.strong != 1 {
			t.Fatalf("a gap at frame %d", i)
		}
		if r.m.left > lease {
			t.Fatalf("started for %v", r.m.left)
		}
	}
	r.frames(1)
	r.want("the end", 0, 0)
	if r.m.calls > 20 {
		t.Errorf("%d calls for one effect", r.m.calls)
	}
}

func TestStops(t *testing.T) {
	e := Effect{Strong: 1, Weak: 1, Duration: time.Second}
	r := newRig(t)
	r.Play(e)
	r.frames(1)
	r.unfocused = true
	r.frames(1)
	r.want("focus lost", 0, 0)
	r.Play(e)
	r.frames(1)
	r.want("played without the focus", 0, 0)
	r.unfocused = false
	r.frames(1)
	r.want("focus back", 0, 0)

	r.Play(e)
	r.frames(1)
	r.held = true
	r.frames(1)
	r.want("paused", 0, 0)
	r.Play(e)
	r.frames(2)
	r.want("a menu's sample", 1, 1)
	r.held = false
	r.StopAll()
	r.frames(1)
	r.want("all stopped", 0, 0)
}

func TestBadEffects(t *testing.T) {
	r := newRig(t)
	nan := float32(math.NaN())
	for _, e := range []Effect{{}, {Strong: 1}, {Duration: time.Second}, {Strong: nan, Weak: -1, Duration: time.Second}, {Strong: 1, Duration: -1}} {
		if r.Play(e) != 0 {
			t.Errorf("%+v plays", e)
		}
	}
	r.Play(Effect{Strong: 7, Weak: nan, Duration: time.Hour})
	r.frames(1)
	r.want("limited", 1, 0)
	if r.list[0].left > MaxDuration {
		t.Error("the length is not limited")
	}
	r.SetStrength(nan)
	if r.Strength() != 0 {
		t.Error("NaN is a strength")
	}
	for range 2 * MaxEffects {
		r.Play(Effect{Strong: 1, Duration: time.Second})
	}
	if len(r.list) != MaxEffects {
		t.Errorf("%d effects", len(r.list))
	}
}

// The plugin runs in an app, stops the motors at the end and does without a
// window.
func TestApp(t *testing.T) {
	m := &motors{}
	for _, p := range []*Plugin{NewPlugin(Config{Vibrator: m}), NewPlugin(Config{})} {
		app := core.NewApp(p)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		p.Play(Effect{Strong: 1, Duration: time.Second})
		if err := app.FrameUpdate(frame); err != nil {
			t.Fatal(err)
		}
		if m.strong != 1 {
			t.Fatal("no vibration")
		}
		app.Clock().SetPaused(true)
		if err := app.FrameUpdate(frame); err != nil {
			t.Fatal(err)
		}
		if p.out != nil && m.strong != 0 {
			t.Fatal("vibrates in a pause")
		}
		p.Play(Effect{Strong: 1, Duration: time.Second})
		if err := app.FrameUpdate(frame); err != nil {
			t.Fatal(err)
		}
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
		if p.out != nil && m.strong != 0 {
			t.Fatal("vibrates after the end")
		}
		m.strong = 1 // the second plugin has no motors to run
	}
}

// window is a window with motors, added after the plugin.
type window struct {
	core.BasePlugin
	platform.Window
	*motors
}

func (window) ID() string                  { return "window" }
func (window) Provides() []core.Capability { return []core.Capability{platform.CapWindow} }
func (w window) Init(app *core.App) error {
	app.SetResource[platform.Window](w)
	return nil
}

func TestFindsTheWindow(t *testing.T) {
	m := &motors{}
	p := NewPlugin(Config{})
	app := core.NewApp(p, window{motors: m})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	p.Play(Effect{Weak: 1, Duration: time.Second})
	if err := app.FrameUpdate(frame); err != nil {
		t.Fatal(err)
	}
	if m.weak != 1 {
		t.Fatal("the window's motors do not run")
	}
}
