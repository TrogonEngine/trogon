package anim

import (
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// MotionFeatures are in character space. Feet are ankle positions, Future
// contains desired root offsets at two fixed horizons (e.g. 0.2s and 0.5s).
type MotionFeatures struct {
	Velocity     mgl32.Vec3
	Feet, Future [2]mgl32.Vec3
}

type MotionSample struct {
	Clip, Tick uint16
	MotionFeatures
}

type Matcher struct {
	samples []MotionSample
	clips   []Clip
}

func (f MotionFeatures) valid() bool {
	return length2(f.Velocity) < 1e10 && length2(f.Feet[0]) < 1e10 && length2(f.Feet[1]) < 1e10 && length2(f.Future[0]) < 1e10 && length2(f.Future[1]) < 1e10
}

// NewMatcher snapshots a sampled locomotion library. Equal costs prefer
// earlier entries, so the artist controls tie breaks.
func NewMatcher(clips []Clip, samples []MotionSample) (*Matcher, error) {
	if len(samples) == 0 || len(clips) > 1<<16 {
		return nil, fmt.Errorf("invalid motion library size")
	}
	for _, c := range clips {
		if err := c.Validate(); err != nil {
			return nil, err
		}
	}
	for i, s := range samples {
		if int(s.Clip) >= len(clips) || s.Tick >= clips[s.Clip].Duration || !s.valid() {
			return nil, fmt.Errorf("invalid motion sample %d", i)
		}
	}
	return &Matcher{slices.Clone(samples), slices.Clone(clips)}, nil
}

// Match selects a target at a decision tick. The current phase has a small
// continuation bonus to avoid restarting a matching stride. Between searches
// call Clock.Advance normally, which emits the markers at the sample's tick
// too when the clock went there, then solve ground contact with Footing.
func (m *Matcher) Match(c *Clock, want MotionFeatures) (MotionSample, error) {
	if m == nil || len(m.samples) == 0 || c == nil || !want.valid() || c.Started && (int(c.Current) >= len(m.clips) || c.Time > uint64(m.clips[c.Current].Duration)*One) {
		return MotionSample{}, fmt.Errorf("invalid motion query")
	}
	bestCost := float64(1e30)
	var best MotionSample
	keep := false
	for _, s := range m.samples {
		cost := length2(want.Velocity.Sub(s.Velocity))
		for i := range 2 {
			cost += float64(length2(want.Future[i].Sub(s.Future[i]))*2) + length2(want.Feet[i].Sub(s.Feet[i]))
		}
		delta := absTick(c.Time/One, uint64(s.Tick))
		if clip := m.clips[s.Clip]; clip.Loop && delta <= uint64(clip.Duration) {
			delta = min(delta, uint64(clip.Duration)-delta)
		}
		near := c.Started && s.Clip == c.Current && delta <= 2
		if !near {
			cost += .025
		}
		if cost < bestCost {
			bestCost, best, keep = cost, s, near
		}
	}
	if !keep {
		c.Previous, c.From = c.Current, c.Time
		c.Current, c.Time, c.Blended = best.Clip, uint64(best.Tick)*One, 0
		if !c.Started {
			c.Previous, c.From, c.Blended = c.Current, c.Time, m.clips[c.Current].Fade
		}
		c.Started, c.Jumped = true, true
	}
	return best, nil
}
func absTick(a, b uint64) uint64 { return max(a, b) - min(a, b) }
