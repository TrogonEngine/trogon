package diagnostics

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestWatchStateRules(t *testing.T) {
	const ms = time.Millisecond
	half := func(start time.Duration) int64 { return int64(start) + 1 }
	newW := func() *watchState { return &watchState{limit: 100 * ms, period: 25 * ms} }

	t.Run("fires once past the limit", func(t *testing.T) {
		w := newW()
		var fired int
		for now := 25 * ms; now <= 400*ms; now += 25 * ms {
			if w.check(now, half(10*ms), core.AppActive) {
				fired++
				if now <= 110*ms {
					t.Errorf("fired at %v, before the limit", now)
				}
			}
		}
		if fired != 1 {
			t.Errorf("fired %d times, want 1", fired)
		}
	})
	t.Run("between halves", func(t *testing.T) {
		w := newW()
		for now := 25 * ms; now <= 1000*ms; now += 25 * ms {
			if w.check(now, 0, core.AppActive) {
				t.Fatalf("fired at %v with no half running", now)
			}
		}
	})
	t.Run("a new half restarts the count", func(t *testing.T) {
		w := newW()
		for now := 25 * ms; now <= 1000*ms; now += 25 * ms {
			if w.check(now, half(now-10*ms), core.AppActive) {
				t.Fatalf("fired at %v though every half was short", now)
			}
		}
	})
	t.Run("suspended", func(t *testing.T) {
		w := newW()
		for now := 25 * ms; now <= 1000*ms; now += 25 * ms {
			if w.check(now, half(0), core.AppSuspended) {
				t.Fatalf("fired at %v while suspended", now)
			}
		}
		// Resumed: the half's time counts from the last suspended check.
		var firedAt time.Duration
		for now := 1025 * ms; now <= 1200*ms && firedAt == 0; now += 25 * ms {
			if w.check(now, half(0), core.AppActive) {
				firedAt = now
			}
		}
		if firedAt != 1125*ms {
			t.Fatalf("fired at %v after resuming in a hung half, want 1125ms", firedAt)
		}
	})
	t.Run("process frozen", func(t *testing.T) {
		// System sleep or a debugger: the checks stop, then time jumps.
		w := newW()
		w.check(25*ms, half(10*ms), core.AppActive)
		if w.check(5*time.Second, half(10*ms), core.AppActive) {
			t.Fatal("fired after a jump in time")
		}
		if w.check(5*time.Second+50*ms, half(10*ms), core.AppActive) {
			t.Fatal("fired 50 ms after the jump")
		}
		if !w.check(5*time.Second+125*ms, half(10*ms), core.AppActive) {
			t.Fatal("did not fire once the half had run past the limit after the jump")
		}
	})
}

// TestHangStateRules has frames that run past the limit before, in and after a
// script. All start at 10 ms, with a limit of 100 ms.
func TestHangStateRules(t *testing.T) {
	const ms = time.Millisecond
	type span struct{ from, to time.Duration }
	for _, tt := range []struct {
		name           string
		scripts        []span
		end            time.Duration // of the frame
		frames, script []time.Duration
	}{
		{"no script", nil, 400 * ms, []time.Duration{125 * ms}, nil},
		{"a short script at the limit", []span{{75 * ms, 150 * ms}}, 400 * ms, []time.Duration{150 * ms}, nil},
		{"short scripts one after the other", []span{{25 * ms, 100 * ms}, {100 * ms, 175 * ms}}, 400 * ms, []time.Duration{175 * ms}, nil},
		{"the frame ends with the script", []span{{75 * ms, 150 * ms}}, 150 * ms, nil, nil},
		{"a script after the report", []span{{150 * ms, 200 * ms}}, 400 * ms, []time.Duration{125 * ms}, nil},
		{"a runaway script", []span{{25 * ms, 300 * ms}}, 350 * ms, nil, []time.Duration{150 * ms}},
		{"a hang after a runaway script", []span{{25 * ms, 300 * ms}}, 600 * ms, []time.Duration{400 * ms}, []time.Duration{150 * ms}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHangState(100*ms, 25*ms)
			var frames, scripts []time.Duration
			for now := 25 * ms; now <= 1000*ms; now += 25 * ms {
				half, seq := int64(10*ms)+1, uint64(0)
				if now >= tt.end {
					half = 0
				}
				for i, s := range tt.scripts {
					if now >= s.from && now < s.to {
						seq = uint64(i + 1)
					}
				}
				frame, script := h.check(now, half, seq, core.AppActive)
				if frame {
					frames = append(frames, now)
				}
				if script {
					scripts = append(scripts, now)
				}
			}
			if !slices.Equal(frames, tt.frames) || !slices.Equal(scripts, tt.script) {
				t.Errorf("the frame was reported at %v and the script at %v, want %v and %v", frames, scripts, tt.frames, tt.script)
			}
		})
	}
}

func watchdogConfig(t *testing.T, stderr *syncBuffer) Config {
	return Config{Dir: t.TempDir(), HangLimit: 100 * time.Millisecond, HitchThreshold: -1, Stderr: stderr}
}

func TestWatchdogReportsAHungFrame(t *testing.T) {
	var stderr syncBuffer
	d := NewPlugin(watchdogConfig(t, &stderr))
	others := &systemsPlugin{systems: map[core.Stage][]core.System{
		core.Update: {{Name: "t.hang", Run: func(c *core.SystemCtx) {
			if c.Time().Frame == 3 {
				time.Sleep(500 * time.Millisecond)
			}
		}}},
	}}
	app := start(t, d, others)
	if err := (core.ManualDriver{Frames: 5}).Drive(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	if n := d.Stats().Hangs; n != 1 {
		t.Fatalf("%d hangs reported, want 1; stderr:\n%s", n, stderr.String())
	}
	files, _ := filepath.Glob(filepath.Join(d.Config().Dir, "hang-*.txt"))
	if len(files) != 1 {
		t.Fatalf("hang reports: %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	for _, want := range []string{"trogon hang report", "frame 3 has been in Update", "== all goroutines ==", "TestWatchdogReportsAHungFrame", "== build ==", "== last frames"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if !strings.Contains(stderr.String(), "frame 3 hung in Update") {
		t.Errorf("stderr: %s", stderr.String())
	}
}

// TestWatchdogIsQuietDuringLegitimatePauses covers the three ways a frame
// legitimately stops for longer than the limit: the app is suspended in
// the middle of a frame, the window is occluded and the host waits between
// frames, and an active host simply calls no frame for a while (on-demand
// rendering, a tool stepping on request).
func TestWatchdogIsQuietDuringLegitimatePauses(t *testing.T) {
	const pause = 400 * time.Millisecond
	t.Run("suspended mid-frame", func(t *testing.T) {
		var stderr syncBuffer
		d := NewPlugin(watchdogConfig(t, &stderr))
		var app *core.App
		others := &systemsPlugin{systems: map[core.Stage][]core.System{
			// Like a window plugin draining host events in PreUpdate.
			core.PreUpdate: {{Name: "t.host", Run: func(c *core.SystemCtx) {
				if c.Time().Frame == 3 {
					if err := app.SetAppState(core.AppSuspended); err != nil {
						t.Error(err)
					}
				}
			}}},
			core.Update: {{Name: "t.asleep", Run: func(c *core.SystemCtx) {
				if c.Time().Frame == 3 {
					time.Sleep(pause)
				}
			}}},
		}}
		app = start(t, d, others)
		if err := (core.ManualDriver{Frames: 5}).Drive(t.Context(), app); err != nil {
			t.Fatal(err)
		}
		if n := d.Stats().Hangs; n != 0 {
			t.Errorf("%d hangs while suspended; stderr:\n%s", n, stderr.String())
		}
	})
	for _, state := range []core.AppState{core.AppOccluded, core.AppActive} {
		t.Run("idle between frames, "+state.String(), func(t *testing.T) {
			var stderr syncBuffer
			d := NewPlugin(watchdogConfig(t, &stderr))
			app := start(t, d)
			if err := app.SetAppState(state); err != nil {
				t.Fatal(err)
			}
			drv := core.ManualDriver{}
			for range 3 {
				if err := drv.Step(app); err != nil {
					t.Fatal(err)
				}
				time.Sleep(pause) // the host waits; no half runs
			}
			if n := d.Stats().Hangs; n != 0 {
				t.Errorf("%d hangs between frames; stderr:\n%s", n, stderr.String())
			}
		})
	}
}

func TestStallStateRules(t *testing.T) {
	const ms = time.Millisecond
	end := func(at time.Duration) int64 { return int64(at) + 1 }
	newS := func() *stallState { return &stallState{limit: 100 * ms, period: 25 * ms} }

	t.Run("fires once past the limit", func(t *testing.T) {
		s := newS()
		fired := 0
		for now := 25 * ms; now <= 400*ms; now += 25 * ms {
			if s.check(now, false, end(10*ms), core.AppActive) {
				fired++
				if now <= 110*ms {
					t.Errorf("fired at %v, before the limit", now)
				}
			}
		}
		if fired != 1 {
			t.Errorf("fired %d times, want 1", fired)
		}
	})
	t.Run("quiet while halves run, before the first, or short gaps", func(t *testing.T) {
		s := newS()
		for now := 25 * ms; now <= 1000*ms; now += 25 * ms {
			if s.check(now, true, end(0), core.AppActive) || s.check(now, false, 0, core.AppActive) || s.check(now, false, end(now-10*ms), core.AppActive) {
				t.Fatalf("fired at %v", now)
			}
		}
	})
	for _, st := range []core.AppState{core.AppOccluded, core.AppSuspended} {
		t.Run(st.String(), func(t *testing.T) {
			s := newS()
			for now := 25 * ms; now <= 1000*ms; now += 25 * ms {
				if s.check(now, false, end(0), st) {
					t.Fatalf("fired at %v while %s", now, st)
				}
			}
			// Back to active: the gap counts from the last such check.
			var firedAt time.Duration
			for now := 1025 * ms; now <= 1300*ms && firedAt == 0; now += 25 * ms {
				if s.check(now, false, end(0), core.AppUnfocused) {
					firedAt = now
				}
			}
			if firedAt <= 1100*ms {
				t.Errorf("fired at %v, want after 1100ms", firedAt)
			}
		})
	}
	t.Run("frozen process", func(t *testing.T) {
		s := newS()
		s.check(25*ms, false, end(10*ms), core.AppActive)
		if s.check(5000*ms, false, end(10*ms), core.AppActive) {
			t.Error("fired on the first check after the process was frozen")
		}
	})
}

// TestStallReport: a host that stops calling frames while the app is
// active gets one stall report, with the stacks; with the limit off, none.
func TestStallReport(t *testing.T) {
	for _, limit := range []time.Duration{0, 60 * time.Millisecond} {
		t.Run(fmt.Sprint("limit ", limit), func(t *testing.T) {
			var stderr syncBuffer
			cfg := watchdogConfig(t, &stderr)
			cfg.StallLimit = limit
			d := NewPlugin(cfg)
			app := start(t, d)
			drv := core.ManualDriver{}
			for range 2 {
				if err := drv.Step(app); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(400 * time.Millisecond) // the host is stuck outside the frame
			if err := drv.Step(app); err != nil {
				t.Fatal(err)
			}
			want := uint64(0)
			if limit > 0 {
				want = 1
			}
			if n := d.Stats().Stalls; n != want {
				t.Fatalf("%d stalls, want %d; stderr:\n%s", n, want, stderr.String())
			}
			files, _ := filepath.Glob(filepath.Join(d.Config().Dir, "stall-*.txt"))
			if len(files) != int(want) {
				t.Fatalf("stall reports: %v", files)
			}
			if want == 0 {
				return
			}
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{"trogon stall report", "no frame half has started", "== all goroutines ==", "TestStallReport"} {
				if !strings.Contains(string(data), s) {
					t.Errorf("report lacks %q", s)
				}
			}
		})
	}
}
