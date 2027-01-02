package mixer

import (
	"math"
	"testing"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func TestPauseFreezesAfterFade(t *testing.T) {
	m := New(stereo, 1)
	m.Submit(play(1, a.SFX, tone(0)))
	buf := make([]float32, 1024)
	m.Render(buf)
	before := m.find(1).phase
	prev := buf[len(buf)-1]
	for _, paused := range []bool{true, false} {
		m.Submit(a.Command{Kind: a.Pause, Paused: paused})
		// The transition crosses a callback boundary.
		m.Render(buf[:64])
		m.Render(buf[64:])
		for i := 0; i < len(buf); i += 2 {
			if math.Abs(float64(buf[i]-prev)) > .002 || buf[i] != buf[i+1] {
				t.Fatalf("pause %t at frame %d: %g -> %g, %g", paused, i/2, prev, buf[i], buf[i+1])
			}
			prev = buf[i]
		}
		if paused {
			m.Render(buf)
			if prev != 0 || m.find(1).phase != before+float64(fadeFrames(stereo.Rate)) {
				t.Fatal("pause did not stop at the end of the fade", prev, m.find(1).phase)
			}
		} else if prev != .25 {
			t.Fatal("resume did not reach full level", prev)
		}
	}
}

func TestDuckFollowsVoiceLevel(t *testing.T) {
	for _, tc := range []struct {
		distance float32
		door     bool
		lo, hi   float32
	}{{1, false, .50, .51}, {20, false, .89, .95}, {30, true, 1, 1}, {300, false, 1, 1}} {
		m := New(stereo, 2)
		m.Submit(play(1, a.Music, tone(0)))
		buf := make([]float32, 1024)
		m.Render(buf)
		v := play(2, a.Voice, tone(0))
		v.Sound.Spatial = true
		v.Sound.Pose.Position[0] = tc.distance // hard right, measure music on the left
		if tc.door {
			v.Sound.Pose.Room = 1
			m.Submit(a.Command{Kind: a.Door, From: 0, To: 1, Closed: true})
		}
		m.Submit(v)
		prev := buf[len(buf)-2]
		m.Render(buf)
		for j := 0; j < len(buf); j += 2 {
			if math.Abs(float64(buf[j]-prev)) > .001 {
				t.Fatalf("abrupt duck at frame %d: %g -> %g", j/2, prev, buf[j])
			}
			prev = buf[j]
		}
		m.Render(buf)
		if gain := buf[len(buf)-2] / .25; gain < tc.lo || gain > tc.hi {
			t.Errorf("distance %g, door %t: music gain %g", tc.distance, tc.door, gain)
		}
	}
}

func TestFullMixerReplacesLowestVirtualVoice(t *testing.T) {
	m := New(stereo, 2)
	clip := tone(0)
	for id := range uint32(MaxVoices) {
		c := play(id, a.SFX, clip)
		c.Sound.Gain = .1
		if id == 23 || id == 42 {
			c.Sound.Priority = -1
		}
		if id == 42 {
			c.Sound.Gain = .01
		}
		m.Submit(c)
	}
	buf := make([]float32, 1024)
	m.Render(buf)
	line := play(150, a.Voice, clip)
	line.Sound.Priority = 100
	m.Submit(line)
	m.Render(buf)
	if m.Dropped() != 0 || !m.Audible(150) || m.find(42) != nil || m.find(23) == nil {
		t.Fatal("high priority sound did not replace the quietest low priority virtual voice")
	}
}
