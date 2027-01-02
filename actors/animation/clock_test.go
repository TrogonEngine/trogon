package anim_test

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/actors/animation"
)

func rates(t *testing.T, check func(*testing.T, uint32)) {
	for _, rate := range []uint32{32768, 65536, 163840} {
		t.Run(map[uint32]string{32768: "half", 65536: "normal", 163840: "fast"}[rate], func(t *testing.T) { check(t, rate) })
	}
}

func TestAnimEventsDuringFade(t *testing.T) {
	rates(t, func(t *testing.T, rate uint32) {
		clips := []anim.Clip{{Name: "old", Loop: true, Duration: 1, Events: []anim.Marker{{Tick: 0, ID: 9}}}, {Name: "new", Duration: 4, Fade: 10, Events: []anim.Marker{{Tick: 1, ID: 1}, {Tick: 2, ID: 2}, {Tick: 2, ID: 3}, {Tick: 4, ID: 4}}}}
		var c anim.Clock
		c.Advance(clips, 0, rate, nil)
		var events []uint16
		for range 9 {
			c.Advance(clips, 1, rate, func(id uint16) { events = append(events, id) })
		}
		if !slices.Equal(events, []uint16{1, 2, 3, 4}) {
			t.Fatal(events)
		}
	})
}
func TestInterruptBeforeEvent(t *testing.T) {
	rates(t, func(t *testing.T, rate uint32) {
		clips := []anim.Clip{{Name: "take", Duration: 5, Events: []anim.Marker{{Tick: 3, ID: 1}}}, {Name: "idle", Duration: 10, Fade: 8}}
		var c anim.Clock
		fail := func(id uint16) { t.Fatal(id) }
		c.Advance(clips, 0, rate, fail)
		for range 10 {
			c.Advance(clips, 1, rate, fail)
		}
	})
}
func TestEventAtLoopSeam(t *testing.T) {
	rates(t, func(t *testing.T, rate uint32) {
		clips := []anim.Clip{{Name: "step", Loop: true, Duration: 1, Events: []anim.Marker{{Tick: 0, ID: 1}}}}
		var c anim.Clock
		n := 0
		for range 6 {
			c.Advance(clips, 0, rate, func(uint16) { n++ })
		}
		if n != 1+int(6*rate/65536) {
			t.Fatal(n)
		}
		clips[0].Events[0].Tick = 1
		if clips[0].Validate() == nil {
			t.Fatal("duplicate seam")
		}
	})
}
func TestTransitionDuringTransition(t *testing.T) {
	rates(t, func(t *testing.T, rate uint32) {
		clips := []anim.Clip{{Name: "idle", Duration: 20}, {Name: "walk", Duration: 20, Fade: 6, Events: []anim.Marker{{Tick: 3, ID: 2}}}, {Name: "run", Duration: 20, Fade: 4, Events: []anim.Marker{{Tick: 0, ID: 3}}}}
		var c anim.Clock
		var events []uint16
		for _, i := range []uint16{0, 1, 2, 2} {
			c.Advance(clips, i, rate, func(id uint16) { events = append(events, id) })
		}
		if !slices.Equal(events, []uint16{3}) || c.Previous != 1 || c.From != uint64(rate)*3 || c.Blended != 2 {
			t.Fatal(c, events)
		}
	})
}
