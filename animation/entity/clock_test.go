package entity

import (
	"math"
	"testing"
	"time"
)

func TestPingPong(t *testing.T) {
	a := Animation{fps: 3, frames: 4}
	for _, loop := range []bool{false, true} {
		mode := Playback{Loop: loop, PingPong: true}
		for i, want := range []int{0, 1, 2, 3, 2, 1, 0, 1, 2, 3, 2, 1, 0} {
			before, n, next, active := a.tick(uint64(i), 3, mode)
			if !loop && i > 6 {
				if active {
					t.Fatal("one shot retained control")
				}
				want = 0
			} else if !active || a.frame(n, mode) != want || next == 0 || before+1 != int64(n) {
				t.Fatal(i, before, n, next, active)
			}
			if got := a.FrameFrom(0, (time.Duration(i)*time.Second+2)/3, mode); got != want {
				t.Fatal(i, got, want)
			}
		}
	}
	mode := Playback{PingPong: true, Loop: true}
	if a.FrameFrom(2, time.Second, mode) != 1 {
		t.Fatal("scrub offset")
	}
	a.frames = 1
	if a.FrameFrom(0, math.MaxInt64, mode) != 0 {
		t.Fatal("single frame")
	}
	if _, _, _, active := a.tick(math.MaxUint64, 60, Playback{PingPong: true}); active {
		t.Fatal("restored one shot")
	}
}
