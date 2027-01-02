package speech_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/crowd/speech"
)

// Every gesture is made, the body beats on every stress, and the arms hang
// before and after the line.
func TestGesture(t *testing.T) {
	l := speech.Greeting()
	var most person.Gesture
	was := l.Gesture(0)
	for at := time.Duration(0); at <= l.Length(); at += time.Second / 60 {
		g, sum := l.Gesture(at), float32(0)
		for i, h := range g.Hold {
			sum += h
			most.Hold[i] = max(most.Hold[i], h)
			if d := h - was.Hold[i]; h < 0 || d > .12 || d < -.12 {
				t.Errorf("at %v gesture %d goes from %v to %v", at, i, was.Hold[i], h)
			}
		}
		if sum > 1.001 {
			t.Errorf("at %v the gestures add up to %v", at, sum)
		}
		was = g
	}
	for i, h := range most.Hold {
		if h < .95 {
			t.Errorf("gesture %d gets only to %v", i, h)
		}
	}
	for _, b := range l.Beats {
		if p := l.Gesture(b).Pulse; p < .99 {
			t.Errorf("at the stress at %v the beat is %v", b, p)
		}
	}
	for _, at := range []time.Duration{0, l.Length() + time.Second} {
		for i, h := range l.Gesture(at).Hold {
			if h > .01 {
				t.Errorf("at %v gesture %d is %v", at, i, h)
			}
		}
	}
}

// What somebody who walks does with the face is another thing for each, is
// accepted by the library, and shuts the eyes now and then.
func TestIdle(t *testing.T) {
	p, err := person.Make()
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]characters.Part, len(p.Parts))
	for i, q := range p.Parts {
		parts[i] = q.Part
	}
	c, err := characters.Assemble(p.Rig.Rig, parts, p.Presets[0].Preset)
	if err != nil {
		t.Fatal(err)
	}
	first := speech.Idle(0).Blink.Starts[0]
	for n := range 8 {
		s := speech.Idle(n)
		if _, err := c.Perform(s); err != nil {
			t.Errorf("%d: %v", n, err)
		}
		if len(s.Blink.Starts) < 3 {
			t.Errorf("%d blinks only %d times", n, len(s.Blink.Starts))
		}
		if n > 0 && s.Blink.Starts[0] == first {
			t.Errorf("%d blinks with the first", n)
		}
	}
}

func ExampleLine() {
	l := speech.Greeting()
	s := l.Script([3]float64{0, 0, 1}) // to somebody a metre ahead
	fmt.Printf("%.1f s of sound, %d stresses, %d lip shapes\n", l.Length().Seconds(), len(l.Beats), len(s.Speech.Cues))
	// Output: 6.6 s of sound, 8 stresses, 47 lip shapes
}
