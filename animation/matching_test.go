package anim

import (
	"slices"
	"testing"
)

func TestMotionSearch(t *testing.T) {
	clips := []Clip{{Name: "idle", Duration: 12, Loop: true}, {Name: "run", Duration: 18, Loop: true, Fade: 4}}
	samples := []MotionSample{{}, {Clip: 1, Tick: 7}}
	samples[1].Velocity[2] = 4
	m, err := NewMatcher(clips, samples)
	if err != nil {
		t.Fatal(err)
	}
	var c Clock
	if _, err = m.Match(&c, MotionFeatures{}); err != nil {
		t.Fatal(err)
	}
	c.Advance(clips, 0, uint32(One), nil)
	if _, err = m.Match(&c, samples[1].MotionFeatures); err != nil || c.Current != 1 || c.Time != 7*One || c.From != One {
		t.Fatal(c, err)
	}
	c.Advance(clips, 1, uint32(One), nil)
	if _, err = m.Match(&c, samples[1].MotionFeatures); err != nil || c.Time != 8*One || c.Blended != 1 {
		t.Fatal(c, err)
	}
}

// The markers at the tick that a search goes to are heard once, as when the
// clock enters the clip by itself.
func TestMotionSearchEmitsTheMarker(t *testing.T) {
	clips := []Clip{{Name: "idle", Duration: 12, Loop: true, Events: []Marker{{0, 7}}}, {Name: "run", Duration: 18, Loop: true, Events: []Marker{{0, 1}, {9, 2}, {11, 3}}}}
	for _, c := range []struct {
		tick   uint16
		moving bool // from another clip
		want   []uint16
	}{{0, false, []uint16{1}}, {0, true, []uint16{1}}, {9, true, []uint16{2, 3}}, {8, true, []uint16{2, 3}}} {
		m, err := NewMatcher(clips, []MotionSample{{Clip: 1, Tick: c.tick}})
		if err != nil {
			t.Fatal(err)
		}
		var clock Clock
		if c.moving {
			clock.Advance(clips, 0, uint32(3*One), nil)
		}
		if _, err := m.Match(&clock, MotionFeatures{}); err != nil {
			t.Fatal(err)
		}
		var heard []uint16
		for tick := range 4 {
			clock.Advance(clips, 1, uint32(One), func(id uint16) { heard = append(heard, id) })
			if tick > 0 {
				continue
			}
			if _, err := m.Match(&clock, MotionFeatures{}); err != nil { // goes on with what plays
				t.Fatal(err)
			}
		}
		if !slices.Equal(heard, c.want) {
			t.Errorf("to tick %d, moving %v: heard %v, want %v", c.tick, c.moving, heard, c.want)
		}
	}
}
