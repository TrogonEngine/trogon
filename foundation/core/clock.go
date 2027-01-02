package core

import (
	"fmt"
	"math"
	"time"
)

// Defaults for the simulation clock; see [FrameConfig].
const (
	// DefaultTickRate is the number of simulation ticks per second when
	// none is configured.
	DefaultTickRate = 60
	// DefaultMaxTicksPerFrame is the most ticks one frame runs when no cap
	// is configured.
	DefaultMaxTicksPerFrame = 4
)

// Bounds on the clock's settings. Together they keep the accumulator far
// from overflow: it never exceeds maxTickCap x tickUnit x maxTimeScale.
const (
	maxTickRate  = 10_000 // ticks per second
	maxTickCap   = 1_000  // ticks per frame
	maxTimeScale = 1_000  // simulated seconds per real second
)

// tickUnit is one tick in accumulator units. The accumulator counts
// nanoseconds multiplied by the tick rate, so a tick is exactly tickUnit
// units at every rate, including the rates whose period is not a whole
// number of nanoseconds (60 Hz is one of them).
const tickUnit = int64(time.Second)

// ErrFrameConfig reports an invalid frame or clock setting: a tick rate, a
// tick cap or a time scale outside its range, an unknown [AppState], or a
// negative [ManualDriver] delta.
const ErrFrameConfig Error = "core: invalid frame configuration"

// Clock is the simulation clock: the tick counter, and the fixed-timestep
// accumulator that turns the real time of each frame into a whole number of
// ticks.
//
// Each frame hands the clock its real delta (see [App.FrameUpdate]). The
// clock never reads a wall clock itself, so the same sequence of deltas
// always gives the same sequence of ticks.
//
//   - The delta is clamped to a real-time budget of MaxTicksPerFrame tick
//     periods. A longer frame (a hitch, a breakpoint, a resume from sleep)
//     is not caught up: the excess is dropped and counted.
//   - The clamped delta, multiplied by the time scale, goes into the
//     accumulator. The frame runs one tick for every whole tick period in
//     it, at most MaxTicksPerFrame. Whole ticks beyond that cap (possible
//     only with a time scale above 1) are dropped and counted too.
//   - What is left is less than one tick. It stays in the accumulator for
//     the next frame and, as a fraction of a tick, is the interpolation
//     alpha: presentation blends each object from its previous transform
//     (alpha 0) to its current one (alpha 1).
//
// The accumulator is an integer, so nothing drifts: frames whose deltas add
// up to one second run exactly TickRate ticks, unless time was dropped.
//
// While the clock is paused, time does not enter the accumulator, no tick
// runs, and alpha keeps its value. [Clock.RequestTicks] runs exact ticks
// whether the clock is paused or not; a frame that runs requested ticks
// ignores its delta and forces alpha to 1, so the stepped state is shown
// exactly.
//
// A host paced by the display (vsync) can turn on snapping with
// [Clock.SetSnap]. When the average frame delta (over about 32 frames) is
// within 2% of a whole number of tick periods, or of one tick period
// divided by 2 to 8, that period is the frame period, and each delta within
// the tolerance of a whole number of frame periods (a missed vsync is two)
// counts as exactly that. On a display whose refresh almost equals the tick
// rate (59.94 Hz against 60) each frame then runs one tick, instead of 0, 1
// or 2 as the accumulator drifts across a tick boundary. The simulation
// runs as much slower or faster than real time as the two rates differ.
//
// Simulation time is counted in ticks and computed as tick / rate in
// float64 (see [FrameTime.Seconds]); nothing accumulates seconds.
//
// A Clock is not synchronized. Read and change it on the goroutine that
// drives the frame, between frames or from a system; other goroutines go
// through [App.Do]. Play worlds share [App.Clock], except that a step-only
// world keeps its own tick counter (see [World.Tick]).
//
// The zero Clock is at tick 0, running, at [DefaultTickRate] with
// [DefaultMaxTicksPerFrame] and a time scale of 1.
//
//god3:world
type Clock struct {
	rate      int64         // ticks per second; 0 means DefaultTickRate
	maxTicks  int64         // most ticks per frame; 0 means DefaultMaxTicksPerFrame
	tick      uint64        // ticks begun so far
	acc       int64         // time not yet simulated, in accumulator units; below tickUnit between frames
	requested int64         // ticks asked for with RequestTicks and not yet run
	scale     float64       // time scale; meaningful only when scaled is set
	dropped   time.Duration // simulation time dropped so far; saturates
	drops     uint64        // frames that dropped time
	snap      time.Duration // snapping tolerance; 0: off
	snapped   uint64        // frames whose delta was snapped
	avg       int64         // running average of the frame deltas, in accumulator units
	alpha     float32
	paused    bool
	scaled    bool // SetTimeScale was called; otherwise the time scale is 1
}

// Tick returns the number of the tick being simulated, or of the last tick
// simulated when none is running. Ticks count from 1; 0 means no tick has
// run yet.
func (c *Clock) Tick() uint64 { return c.tick }

// TickRate returns the number of ticks per second of simulation time.
func (c *Clock) TickRate() int {
	if c.rate == 0 {
		return DefaultTickRate
	}
	return int(c.rate)
}

// MaxTicksPerFrame returns the most ticks one frame runs. Multiplied by the
// tick period it is also the real-time budget a frame's delta is clamped to.
func (c *Clock) MaxTicksPerFrame() int {
	if c.maxTicks == 0 {
		return DefaultMaxTicksPerFrame
	}
	return int(c.maxTicks)
}

// Alpha returns the interpolation alpha computed by the latest frame: how
// far, as a fraction of one tick in [0, 1], presentation time is past the
// last simulated tick. It is 1 after a frame that ran requested ticks. It
// is presentation data; the simulation must not read it.
func (c *Clock) Alpha() float32 { return c.alpha }

// Paused reports whether the clock was paused with [Clock.SetPaused]. It
// does not report an App holding the simulation because of its [AppState].
func (c *Clock) Paused() bool { return c.paused }

// SetPaused pauses or resumes the clock. The change applies from the next
// time a frame advances the clock, which is after its PreUpdate stage: a
// frame that has already started its ticks finishes them.
//
// Pausing keeps the accumulator, so resuming continues where the clock
// stopped, without a jump. Frames keep running while paused; only
// FixedUpdate is skipped.
func (c *Clock) SetPaused(paused bool) { c.paused = paused }

// TimeScale returns the number of simulated seconds per real second.
func (c *Clock) TimeScale() float64 {
	if !c.scaled {
		return 1
	}
	return c.scale
}

// SetTimeScale sets the number of simulated seconds per real second, from 0
// (time stands still) to 1000. It changes how fast ticks come due, never
// the length of a tick. The per-frame cap still holds: at a scale the frame
// rate cannot keep up with, the excess is dropped and counted.
//
// It fails with [ErrFrameConfig] if scale is negative, not a number, or
// above 1000.
func (c *Clock) SetTimeScale(scale float64) error {
	if !(scale >= 0 && scale <= maxTimeScale) { // also rejects NaN
		return fmt.Errorf("%w: time scale %v is not in [0, %d]", ErrFrameConfig, scale, maxTimeScale)
	}
	c.scale, c.scaled = scale, true
	return nil
}

// RequestTicks asks for n exact ticks, as in a paused editor or a headless
// run. The clock takes up to MaxTicksPerFrame from the queue each frame,
// even when paused, ignoring that frame's delta. By default the App runs
// all ticks due. A custom [TickDriver] decides how many to run after the
// clock has taken them from the queue. n <= 0 does nothing.
func (c *Clock) RequestTicks(n int) {
	if n <= 0 {
		return
	}
	if int64(n) > math.MaxInt64-c.requested {
		c.requested = math.MaxInt64
		return
	}
	c.requested += int64(n)
}

// CancelTicks takes n of the requested ticks that have not run back, or all
// of them if there are fewer. n <= 0 does nothing.
func (c *Clock) CancelTicks(n int) {
	c.requested -= min(c.requested, int64(max(n, 0)))
}

// RequestedTicks returns how many requested ticks remain in the clock's queue.
func (c *Clock) RequestedTicks() int {
	return int(min(c.requested, math.MaxInt))
}

// Restore sets the tick counter back (or forward) to tick, for restoring a
// world snapshot taken at the end of that tick (sim.restore): the next
// tick to run is tick+1. Requested ticks not yet run and the accumulator's
// remainder are dropped, and alpha is 1, as after a stepped tick; pause,
// rate and time scale are kept. Every world ticking on this clock moves
// with it, so call it only when the restored world is the only play world,
// between frames (at the safe point).
func (c *Clock) Restore(tick uint64) {
	c.tick = tick
	c.requested = 0
	c.acc = 0
	c.alpha = 1
}

// Dropped returns the total simulation time the clock has refused to catch
// up on: time beyond the real-time budget of a long frame (multiplied by
// the time scale), and whole ticks beyond the per-frame cap. Time that
// passes while the clock is paused is not dropped time.
func (c *Clock) Dropped() time.Duration { return c.dropped }

// Drops returns the number of frames that dropped time; see
// [Clock.Dropped].
func (c *Clock) Drops() uint64 { return c.drops }

// DefaultSnap is a snapping tolerance for hosts paced by the display: wide
// enough for half a millisecond of frame-time jitter.
const DefaultSnap = 500 * time.Microsecond

// maxSnapDivisor is the highest refresh multiple of the tick rate that
// snaps: 8 frames per tick (480 Hz at 60 ticks).
const maxSnapDivisor = 8

// SetSnap sets the snapping tolerance (see [Clock]); zero or negative
// turns snapping off, the default. [DefaultSnap] suits a vsynced window.
func (c *Clock) SetSnap(tolerance time.Duration) { c.snap = max(tolerance, 0) }

// Snap returns the snapping tolerance; zero when snapping is off.
func (c *Clock) Snap() time.Duration { return c.snap }

// Snapped returns the number of frames whose delta was snapped.
func (c *Clock) Snapped() uint64 { return c.snapped }

// snapUnits snaps a frame's clamped delta, in accumulator units; see
// [Clock].
func (c *Clock) snapUnits(units int64) int64 {
	if c.snap <= 0 || units <= 0 {
		return units
	}
	if c.avg == 0 {
		c.avg = units
	} else {
		c.avg += (units - c.avg) / 32
	}
	period := framePeriod(c.avg)
	if period == 0 {
		return units
	}
	// No clamped frame spans more than maxTickCap seconds, even at
	// one tick per second. Bound the tolerance before scaling it.
	tol := min(int64(c.snap), maxTickCap*tickUnit) * int64(c.TickRate())
	if j := (units + period/2) / period; j >= 1 && units >= j*period-tol && units <= j*period+tol {
		c.snapped++
		return j * period
	}
	return units
}

// framePeriod returns the period, in accumulator units, that an average
// frame delta of avg is within 2% of: a whole number of ticks, or one tick
// divided by 2 to maxSnapDivisor. It returns 0 for none.
func framePeriod(avg int64) int64 {
	within := func(p int64) bool { return avg >= p-p/50 && avg <= p+p/50 }
	if k := (avg + tickUnit/2) / tickUnit; k >= 1 && within(k*tickUnit) {
		return tickUnit
	}
	if d := (tickUnit + avg/2) / avg; d >= 2 && d <= maxSnapDivisor && within(tickUnit/d) {
		return tickUnit / d
	}
	return 0
}

// configure sets the tick rate and the tick cap. Both are already validated;
// zero selects the default.
func (c *Clock) configure(rate, maxTicks int) {
	c.rate, c.maxTicks = int64(rate), int64(maxTicks)
}

// resetAccumulator discards the time not yet simulated.
func (c *Clock) resetAccumulator() { c.acc = 0 }

// clampDelta clamps one frame's real delta to budget tick periods of real
// time and returns the clamped delta and the excess. A negative delta, which
// only a broken host timer produces, counts as zero.
//
// The limit is rounded up to a whole nanosecond so that a frame of exactly
// budget tick periods is never short by a fraction of one; advance bounds
// the rounding.
func (c *Clock) clampDelta(dt time.Duration, budget int) (delta, excess time.Duration) {
	if dt <= 0 {
		return 0, 0
	}
	rate := int64(c.TickRate())
	limit := time.Duration((int64(budget)*tickUnit + rate - 1) / rate)
	if dt > limit {
		return limit, dt - limit
	}
	return dt, 0
}

// advance moves the clock by one frame and returns how many ticks the frame
// runs. delta and excess come from clampDelta; hold is true when something
// other than the clock's own pause holds the simulation.
//
// It does not count the ticks: the frame calls beginTick for each one it
// runs.
func (c *Clock) advance(delta, excess time.Duration, hold bool) int {
	maxTicks := int64(c.MaxTicksPerFrame())
	if c.requested > 0 {
		n := min(c.requested, maxTicks)
		c.requested -= n
		c.alpha = 1
		return int(n)
	}
	if c.paused || hold {
		return 0
	}

	// delta is at most maxTicks periods rounded up to a nanosecond, so the
	// product is at most maxTicks ticks plus less than one rate's worth of
	// units; the bound removes that rounding.
	units := c.snapUnits(min(int64(delta)*int64(c.TickRate()), maxTicks*tickUnit))
	if c.scaled {
		units = int64(float64(units) * c.scale)
	}
	c.acc += units

	n := c.acc / tickUnit
	var dropped time.Duration
	if n > maxTicks {
		// Only a time scale above 1 gets here. Drop the whole ticks beyond
		// the cap and keep the fraction, so the alpha stays continuous.
		over := (n - maxTicks) * tickUnit
		c.acc -= over
		dropped = time.Duration(over / int64(c.TickRate()))
		n = maxTicks
	}
	c.acc -= n * tickUnit

	if excess > 0 {
		dropped = addSaturating(dropped, c.scaleDuration(excess))
	}
	if dropped > 0 {
		c.dropped = addSaturating(c.dropped, dropped)
		c.drops++
	}
	c.alpha = float32(float64(c.acc) / float64(tickUnit))
	return int(n)
}

// beginTick starts the next tick.
func (c *Clock) beginTick() { c.tick++ }

// scaleDuration converts real time to simulation time at the current time
// scale, saturating instead of overflowing.
func (c *Clock) scaleDuration(d time.Duration) time.Duration {
	if !c.scaled {
		return d
	}
	f := float64(d) * c.scale
	if f >= math.MaxInt64 {
		return math.MaxInt64
	}
	return time.Duration(f)
}

// addSaturating adds two non-negative durations, stopping at the largest
// duration instead of overflowing.
func addSaturating(a, b time.Duration) time.Duration {
	if b > math.MaxInt64-a {
		return math.MaxInt64
	}
	return a + b
}

// FrameTime is a reading of the clocks, as a system sees it through
// [SystemCtx.Time].
//
// Tick and TickRate are simulation state and are the only fields a
// FixedUpdate system may use. Frame, Delta, Alpha and Ticks describe how
// real time happened to group ticks into frames; they are presentation data,
// and a simulation that read them would stop being deterministic.
type FrameTime struct {
	// Tick is the number of the tick being simulated; outside FixedUpdate,
	// the last tick simulated. Ticks count from 1, and 0 means no tick has
	// run yet.
	Tick uint64
	// TickRate is the number of ticks per second of simulation time.
	TickRate int
	// Frame is the number of the frame: how many update halves have begun.
	// Frames count from 1.
	Frame uint64
	// Delta is the real time this frame covers, clamped to the catch-up
	// budget (see [Clock]). It is not multiplied by the time scale and it
	// keeps flowing while the simulation is paused: it is the delta for UI
	// and other presentation-only animation.
	Delta time.Duration
	// Alpha is the interpolation alpha of this frame; see [Clock.Alpha]. It
	// is computed after the frame's ticks, so it is current from the Update
	// stage onwards.
	Alpha float32
	// Ticks is the number of ticks this frame has run so far. From the
	// Update stage onwards it is the frame's total, which can be zero.
	Ticks int
}

// TickSeconds returns the length of one tick in seconds: the fixed
// timestep.
func (t FrameTime) TickSeconds() float64 { return 1 / float64(t.TickRate) }

// Seconds returns the simulation time at the end of tick Tick, in seconds:
// tick / rate, computed in float64 so that it stays exact enough over many
// hours.
func (t FrameTime) Seconds() float64 { return float64(t.Tick) / float64(t.TickRate) }
