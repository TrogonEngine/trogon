package core

import (
	"math/rand/v2"
	"testing"
	"time"
)

// TestClockSnap feeds the clock the frame deltas of several displays, with
// a quarter millisecond of jitter, and counts the ticks per frame.
func TestClockSnap(t *testing.T) {
	cases := []struct {
		name  string
		hz    float64
		snap  bool
		ticks map[int]bool // the tick counts a frame may run
	}{
		{"59.94 Hz, snapping", 59.94, true, map[int]bool{1: true}},
		{"60.05 Hz, snapping", 60.05, true, map[int]bool{1: true}},
		{"120 Hz, snapping", 119.88, true, map[int]bool{0: true, 1: true}},
		{"30 Hz, snapping", 29.97, true, map[int]bool{2: true}},
		{"144 Hz does not snap", 144, true, nil},
		{"165 Hz does not snap", 165, true, nil},
		{"75 Hz does not snap", 75, true, nil},
		{"59.94 Hz, off", 59.94, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c Clock
			if tc.snap {
				c.SetSnap(DefaultSnap)
			}
			rng := rand.New(rand.NewPCG(1, 2))
			period := time.Duration(float64(time.Second) / tc.hz)
			counts := map[int]int{}
			const frames = 20_000
			for range frames {
				dt := period + time.Duration(rng.Int64N(int64(500*time.Microsecond))) - 250*time.Microsecond
				d, x := c.clampDelta(dt, c.MaxTicksPerFrame())
				counts[c.advance(d, x, false)]++
			}
			if tc.ticks == nil {
				if c.Snapped() != 0 {
					t.Errorf("%d frames snapped, want none", c.Snapped())
				}
				return
			}
			for n, k := range counts {
				if !tc.ticks[n] {
					t.Errorf("%d frames ran %d ticks; counts %v", k, n, counts)
				}
			}
			if c.Snapped() != frames {
				t.Errorf("%d of %d frames snapped", c.Snapped(), frames)
			}
		})
	}

	// Without snapping, 59.94 Hz with jitter runs 0 and 2 ticks in some
	// frames: the judder snapping removes.
	var c Clock
	rng := rand.New(rand.NewPCG(1, 2))
	odd := 0
	for range 20_000 {
		dt := 16_683_350*time.Nanosecond /* 59.94 Hz */ + time.Duration(rng.Int64N(int64(500*time.Microsecond))) - 250*time.Microsecond
		d, x := c.clampDelta(dt, c.MaxTicksPerFrame())
		if n := c.advance(d, x, false); n != 1 {
			odd++
		}
	}
	if odd == 0 {
		t.Error("without snapping no frame ran other than one tick; the test shows nothing")
	}

	// At 59.94 Hz a missed vsync (a frame of two periods) runs two ticks,
	// and the next frame one.
	var m Clock
	m.SetSnap(DefaultSnap)
	p := 16_683_350 * time.Nanosecond
	for range 20 {
		d, x := m.clampDelta(p, m.MaxTicksPerFrame())
		m.advance(d, x, false)
	}
	for _, f := range []struct {
		dt   time.Duration
		want int
	}{{2*p + 100*time.Microsecond, 2}, {p, 1}, {p, 1}} {
		d, x := m.clampDelta(f.dt, m.MaxTicksPerFrame())
		if n := m.advance(d, x, false); n != f.want {
			t.Errorf("a frame of %v ran %d ticks, want %d", f.dt, n, f.want)
		}
	}

	// A hitch is not snapped away: it still drops time.
	var h Clock
	h.SetSnap(DefaultSnap)
	d, x := h.clampDelta(time.Second, h.MaxTicksPerFrame())
	if n := h.advance(d, x, false); n != h.MaxTicksPerFrame() || h.Dropped() == 0 {
		t.Errorf("a 1 s frame ran %d ticks and dropped %v", n, h.Dropped())
	}
}

// TestClockSnapFollowsRefreshChanges: the refresh rate is never queried
// once; snapping follows the measured frame deltas, so a window that moves
// to a monitor with another refresh rate (or a display that changes mode)
// re-snaps within a few dozen frames (§15.11).
func TestClockSnapFollowsRefreshChanges(t *testing.T) {
	var c Clock
	c.SetSnap(DefaultSnap)
	rng := rand.New(rand.NewPCG(3, 4))
	run := func(hz float64, frames int) (snapped uint64, ticks map[int]int) {
		period := time.Duration(float64(time.Second) / hz)
		before := c.Snapped()
		ticks = map[int]int{}
		for range frames {
			dt := period + time.Duration(rng.Int64N(int64(500*time.Microsecond))) - 250*time.Microsecond
			d, x := c.clampDelta(dt, c.MaxTicksPerFrame())
			ticks[c.advance(d, x, false)]++
		}
		return c.Snapped() - before, ticks
	}
	const settle, frames = 200, 2000
	if n, _ := run(59.94, frames); n < frames-settle {
		t.Fatalf("59.94 Hz: %d of %d frames snapped", n, frames)
	}
	// To a 144 Hz monitor: no longer near a whole number of ticks.
	run(144, settle)
	if n, _ := run(144, frames); n != 0 {
		t.Errorf("after moving to 144 Hz, %d frames still snapped", n)
	}
	// To a 120 Hz monitor: snaps again, one tick every other frame.
	run(119.88, settle)
	if n, ticks := run(119.88, frames); n != frames || ticks[2] != 0 {
		t.Errorf("after moving to 120 Hz: %d of %d frames snapped, ticks per frame %v", n, frames, ticks)
	}
}

func TestClockSnapMaxTolerance(t *testing.T) {
	var c Clock
	const tolerance = time.Duration(1<<63 - 1)
	c.SetSnap(tolerance)
	if n := c.advance(16600*time.Microsecond, 0, false); n != 1 || c.Snapped() != 1 || c.Snap() != tolerance {
		t.Fatalf("ran %d ticks, snapped %d frames with tolerance %v", n, c.Snapped(), c.Snap())
	}
}
