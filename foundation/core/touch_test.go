package core

import (
	"math"
	"testing"
)

func TestTouches(t *testing.T) {
	in, now := &Input{}, uint64(0)
	push := func(k InputKind, finger uint16, x, y float32) {
		t.Helper()
		if !in.Push(InputEvent{Kind: k, Device: DeviceTouch, Code: finger, X: x, Y: y}) {
			t.Fatalf("%v of finger %d was refused", k, finger)
		}
	}
	next := func() (*InputSnapshot, []Touch) {
		now++
		in.tick(now)
		s := in.Snapshot()
		return s, s.Touches(nil)
	}

	push(InputPress, 0, 10, 20)
	push(InputTouch, 0, 13, 24)
	push(InputTouch, 0, 16, 28)
	s, all := next()
	if len(s.Events()) != 2 {
		t.Errorf("%d events: moves of one finger did not merge", len(s.Events()))
	}
	want := Touch{X: 16, Y: 28, StartX: 10, StartY: 20, MoveX: 6, MoveY: 8, Down: true, Began: true}
	if len(all) != 1 || all[0] != want || all[0].Distance() != 10 || !s.Pressed(DeviceTouch, 0) {
		t.Fatalf("a new finger is %+v", all)
	}
	if d, _ := s.LastUsed(); d != DeviceTouch {
		t.Errorf("the player used the %v last", d)
	}
	if _, all = next(); all[0].Began || all[0].Ticks != 1 || all[0].MoveX != 0 {
		t.Errorf("a finger that rests is %+v", all[0])
	}

	// Two fingers spread to twice the distance, while both go right by 5.
	push(InputPress, 1, 26, 28)
	next()
	push(InputTouch, 0, 16, 28)
	push(InputTouch, 1, 36, 28)
	s, _ = next()
	if zoom, x, y, ok := s.Pinch(); !ok || math.Abs(float64(zoom-2)) > 1e-6 || x != 5 || y != 0 {
		t.Errorf("the pinch is %g, %g, %g, %v", zoom, x, y, ok)
	}

	push(InputRelease, 0, 17, 28)
	push(InputTouchCancel, 1, 0, 0)
	s, all = next()
	if len(all) != 2 || all[0].Down || all[0].Cancelled || all[0].X != 17 || !all[1].Cancelled || all[1].X != 36 {
		t.Errorf("lifted fingers are %+v", all)
	}
	if !s.Released(DeviceTouch, 1) || s.AnyDown(DeviceTouch) {
		t.Error("a cancelled finger is still down")
	}
	if _, _, _, ok := s.Pinch(); ok {
		t.Error("a pinch without fingers")
	}
	if _, all = next(); len(all) != 0 {
		t.Errorf("fingers stay after they were lifted: %+v", all)
	}

	// A tap within one tick is seen, and the loss of the focus is no tap.
	push(InputPress, 3, 1, 2)
	push(InputRelease, 3, 1, 2)
	if _, all = next(); len(all) != 1 || !all[0].Began || all[0].Down || all[0].Finger != 3 {
		t.Errorf("a short tap is %+v", all)
	}
	push(InputPress, 0, 1, 2)
	in.Push(InputEvent{Kind: InputFocus})
	if _, all = next(); len(all) != 1 || all[0].Down || !all[0].Cancelled {
		t.Errorf("without the focus: %+v", all)
	}

	for _, ev := range []InputEvent{
		{Kind: InputPress, Device: DeviceTouch, Code: MaxTouches},
		{Kind: InputTouch, Device: DeviceMouse},
		{Kind: InputTouch, Device: DeviceTouch, X: float32(math.NaN())},
	} {
		if in.Push(ev) {
			t.Errorf("%+v was accepted", ev)
		}
	}
}

// The recorded events of the ticks give the same fingers and hash back.
func TestTouchReplay(t *testing.T) {
	hash := func(s *InputSnapshot) uint64 {
		h := NewStateHasher(1)
		s.hashTo(&h)
		return h.Sum64()
	}
	live, replay := &Input{}, &Input{}
	for tick := uint64(1); tick <= 60; tick++ {
		f := uint16(tick % 3)
		kind := InputTouch
		if tick%7 < 3 {
			kind = InputPress
		} else if tick%7 == 6 {
			kind = InputRelease
		}
		live.Push(InputEvent{Kind: kind, Device: DeviceTouch, Code: f, X: float32(tick), Y: float32(tick * 2)})
		live.tick(tick)
		for _, ev := range live.Snapshot().Events() {
			ev.Source = SourceReplay
			replay.Push(ev)
		}
		replay.tick(tick)
		if a, b := hash(live.Snapshot()), hash(replay.Snapshot()); a != b {
			t.Fatalf("tick %d: the replay differs", tick)
		}
	}
}
