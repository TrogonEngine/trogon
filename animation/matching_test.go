package anim

import "testing"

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
