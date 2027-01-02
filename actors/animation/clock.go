//god3:sim

// Package anim separates fixed-tick clip clocks from pose evaluation.
package anim

import "fmt"

// One is one clip tick in 16.16 fixed point.
const One uint64 = 1 << 16

type Marker struct{ Tick, ID uint16 }
type Clip struct {
	Name           string
	Duration, Fade uint16
	Loop           bool
	Events         []Marker
}

func (c Clip) Validate() error {
	if c.Duration == 0 || c.Name == "" {
		return fmt.Errorf("invalid clip %q", c.Name)
	}
	for i, e := range c.Events {
		if e.ID == 0 || e.Tick > c.Duration || i > 0 && c.Events[i-1].Tick > e.Tick {
			return fmt.Errorf("invalid marker %d in %s", i, c.Name)
		}
		if c.Loop && e.Tick == c.Duration {
			return fmt.Errorf("loop seam markers in %s belong at tick zero", c.Name)
		}
	}
	return nil
}

// Clock is checkpoint data. A new transition replaces any previous fade,
// taking its outgoing pose from the last target. Events are target-only.
type Clock struct {
	Current, Previous uint16
	Time, From        uint64
	Blended           uint16
	Started           bool
	// Jumped is set by Matcher.Match when it places the clock: the next
	// Advance also emits the markers at Time, as it does on entry to a clip.
	Jumped bool
}

// Advance plays clips[target] by rate units of 16.16 time and advances
// the fade by one call. Validate clips before playback. A nil emit
// discards the markers crossed during this call.
func (c *Clock) Advance(clips []Clip, target uint16, rate uint32, emit func(uint16)) {
	changed := !c.Started || target != c.Current
	if changed {
		c.Previous, c.From = c.Current, c.Time
		c.Current, c.Time, c.Blended = target, 0, 0
		if !c.Started {
			c.Previous = target
			c.Blended = clips[target].Fade
		}
		c.Started = true
	}
	clip := clips[target]
	if c.Blended < clip.Fade {
		c.Blended++
		c.From = advance(clips[c.Previous], c.From, uint64(rate), false, nil)
	}
	c.Time = advance(clip, c.Time, uint64(rate), changed || c.Jumped, emit)
	c.Jumped = false
}

// Visit (old, new] in chronological order, including the markers at old on
// entry and at zero on each wrapped seam, even when one advance crosses several loops.
func advance(clip Clip, t, delta uint64, entry bool, emit func(uint16)) uint64 {
	end := uint64(clip.Duration) * One
	if emit == nil || len(clip.Events) == 0 {
		if clip.Loop {
			return (t + delta) % end
		}
		return min(end, t+delta)
	}
	for {
		next := min(t+delta, end)
		for _, e := range clip.Events {
			when := uint64(e.Tick) * One
			if when > next {
				break
			}
			if when > t || entry && when == t {
				emit(e.ID)
			}
		}
		if !clip.Loop || next < end {
			return next
		}
		delta -= end - t
		t, entry = 0, true
	}
}
