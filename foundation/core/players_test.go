package core_test

import (
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func onPad(n uint8, ev core.InputEvent) core.InputEvent {
	ev.Device, ev.Pad = core.DeviceGamepad, n
	return ev
}

func padPress(n uint8, code uint16) core.InputEvent { return onPad(n, press(core.DeviceGamepad, code)) }

func padRelease(n uint8, code uint16) core.InputEvent {
	return onPad(n, release(core.DeviceGamepad, code))
}

func padStick(n uint8, axis uint16, x float32) core.InputEvent {
	return onPad(n, core.InputEvent{Kind: core.InputAxis, Code: axis, X: x})
}

func connect(n uint8, f core.PadFamily) core.InputEvent {
	return onPad(n, core.InputEvent{Kind: core.InputConnect, X: float32(f)})
}

func unplug(n uint8) core.InputEvent {
	return onPad(n, core.InputEvent{Kind: core.InputDisconnect})
}

const padConfig = `{"move_axes":[0,1],"look_axes":[2,3],"contexts":[
	{"name":"menu","modal":true,"bindings":[]},
	{"name":"play","enabled":true,"bindings":[
	{"action":"jump","device":"keyboard","code":44},{"action":"jump","device":"gamepad","code":0},
	{"action":"use","device":"gamepad","code":1}]}]}`

type padRig struct {
	*testing.T
	app  *core.App
	step func(...core.InputEvent) *core.InputSnapshot
}

func newPadRig(t *testing.T) padRig {
	app, _ := inputApp(t)
	return padRig{t, app, func(evs ...core.InputEvent) *core.InputSnapshot {
		t.Helper()
		for _, ev := range evs {
			if !app.Input().Push(ev) {
				t.Fatalf("refused %+v", ev)
			}
		}
		step(t, app)
		return app.Input().Snapshot()
	}}
}

// Any controller drives a game for one player, and they do not cut each other
// off.
func TestPadsActAsOne(t *testing.T) {
	r := newPadRig(t)
	m, err := core.ParseActionMap([]byte(padConfig))
	if err != nil {
		t.Fatal(err)
	}
	jump := m.Action("jump")
	act := func(evs ...core.InputEvent) core.ActionSnapshot {
		t.Helper()
		in := r.step(evs...)
		s := m.Step(in, core.InputCapture{})
		if got := in.Down(core.DeviceGamepad, 0); got != (s.Down&jump != 0) {
			t.Fatalf("the snapshot says %v and the actions %b", got, s.Down)
		}
		return s
	}
	if s := act(connect(1, core.PadXbox), connect(2, core.PadSwitch), padPress(1, 0), padStick(1, 0, 1), padStick(1, 2, -1)); s.Pressed != jump || s.MoveX != 1 || s.TurnX != -1 {
		t.Fatalf("first controller: %+v", s)
	}
	if s := act(padPress(2, 0), padStick(2, 0, .1)); s.Pressed != 0 || s.Down != jump || s.MoveX != 1 {
		t.Fatalf("second one too: %+v", s)
	}
	if s := act(padRelease(1, 0)); s.Released != 0 || s.Down != jump {
		t.Fatalf("one of two lets go: %+v", s)
	}
	if s := act(unplug(2)); s.Released != jump || s.Down != 0 || s.MoveX != 1 {
		t.Fatalf("the other is unplugged: %+v", s)
	}
	if s := act(unplug(1)); s.MoveX != 0 || s.TurnX != 0 {
		t.Fatalf("the stick is stuck: %+v", s)
	}
	// An event without a number is from the first controller.
	r.step(press(core.DeviceGamepad, 3))
	if in := r.app.Input().Snapshot(); !in.PadDown(1, 3) || in.PadDown(2, 3) || in.PadDown(0, 3) || in.PadDown(9, 3) {
		t.Fatal("wrong controller")
	}
}

func TestLookStickIsCaptured(t *testing.T) {
	r := newPadRig(t)
	m, err := core.ParseActionMap([]byte(padConfig))
	if err != nil {
		t.Fatal(err)
	}
	turn := func(want float32, capture core.InputCapture, evs ...core.InputEvent) {
		t.Helper()
		if s := m.Step(r.step(evs...), capture); s.TurnY != want {
			t.Fatalf("turn %v, want %v", s.TurnY, want)
		}
	}
	turn(.5, core.InputCapture{}, padStick(1, 3, .5))
	turn(0, core.InputCapture{Gamepad: true})
	turn(0, core.InputCapture{}) // it was held through the menu
	turn(0, core.InputCapture{}, padStick(1, 3, 0))
	turn(1, core.InputCapture{}, padStick(1, 3, 1))
	m.SetContext("menu", true)
	turn(0, core.InputCapture{})
	m.SetContext("menu", false)
	turn(0, core.InputCapture{})
	// Let go and pushed again within one tick, as while the clock stood still.
	turn(.5, core.InputCapture{}, padStick(1, 3, 0), padStick(1, 3, .5))
	turn(.5, core.InputCapture{})
}

func TestLastUsed(t *testing.T) {
	r := newPadRig(t)
	want := func(d core.InputDevice, f core.PadFamily, lost bool, evs ...core.InputEvent) {
		t.Helper()
		in := r.step(evs...)
		if gd, gf := in.LastUsed(); gd != d || gf != f || in.PadLost() != lost {
			t.Fatalf("%s %s lost %v, want %s %s %v", gd, gf, in.PadLost(), d, f, lost)
		}
	}
	kb, pad := core.DeviceKeyboard, core.DeviceGamepad
	want(kb, 0, false, connect(1, core.PadSwitch), connect(2, core.PadPlayStation))
	want(pad, core.PadPlayStation, false, padPress(2, 0))
	want(pad, core.PadPlayStation, false, padStick(1, 0, .2), core.InputEvent{Kind: core.InputMotion, Device: core.DeviceMouse, X: 1})
	want(pad, core.PadSwitch, false, padStick(1, 0, -.9))
	want(kb, 0, false, core.InputEvent{Kind: core.InputMotion, Device: core.DeviceMouse, X: 20})
	want(pad, core.PadPlayStation, false, padPress(2, 3))
	want(pad, core.PadPlayStation, false, unplug(1))
	want(kb, 0, true, unplug(2))
	want(kb, 0, false)
}

func TestPlayers(t *testing.T) {
	r := newPadRig(t)
	p, err := core.NewPlayers([]byte(padConfig), 2)
	if err != nil {
		t.Fatal(err)
	}
	jump := p.Actions(0).Action("jump")
	tick := func(evs ...core.InputEvent) (core.ActionSnapshot, core.ActionSnapshot) {
		t.Helper()
		s := p.Step(r.step(evs...), core.InputCapture{})
		return s[0], s[1]
	}
	join := func(player int, d core.DeviceSet) {
		t.Helper()
		if got := p.Joining(); !reflect.DeepEqual(got, []core.DeviceSet{d}) {
			t.Fatalf("joining %v, want %v", got, d)
		}
		if err := p.Assign(player, d); err != nil {
			t.Fatal(err)
		}
	}
	// Press a button to join. That press does nothing else.
	if a, b := tick(connect(1, core.PadXbox), connect(2, core.PadPlayStation), padPress(2, 0), padStick(2, 0, 1)); a.Down != 0 || b.Down != 0 {
		t.Fatal("a device without a player acts")
	}
	join(0, core.PadDevice(2))
	if a, _ := tick(press(core.DeviceKeyboard, 44)); a.Down != 0 || a.MoveX != 0 {
		t.Fatalf("the press that joined acts: %+v", a)
	}
	join(1, core.KeyboardMouse)
	if p.Assign(1, core.PadDevice(2)) == nil || p.Assign(2, 0) == nil || p.Assign(0, 1<<12) == nil {
		t.Fatal("a wrong assignment was accepted")
	}
	tick(padRelease(2, 0), padStick(2, 0, 0), release(core.DeviceKeyboard, 44))
	if a, b := tick(padPress(2, 0), padStick(2, 0, 1)); a.Pressed != jump || a.MoveX != 1 || b.Down != 0 || b.MoveX != 0 {
		t.Fatalf("player 0: %+v, %+v", a, b)
	}
	if a, b := tick(press(core.DeviceKeyboard, 44)); a.Pressed != 0 || b.Pressed != jump {
		t.Fatalf("player 1: %+v, %+v", a, b)
	}
	if d, f := p.LastUsed(0); d != core.DeviceGamepad || f != core.PadPlayStation {
		t.Fatal(d, f)
	}
	if d, _ := p.LastUsed(1); d != core.DeviceKeyboard {
		t.Fatal(d)
	}

	// An idle controller that goes away is nobody's.
	if tick(unplug(1)); len(p.Lost()) != 0 {
		t.Fatal(p.Lost())
	}
	if a, _ := tick(unplug(2)); a.Released != jump || a.MoveX != 0 || !reflect.DeepEqual(p.Lost(), []int{0}) || !p.Missing(0) || p.Missing(1) {
		t.Fatalf("%+v, lost %v", a, p.Lost())
	}
	// It comes back and plays again.
	if a, _ := tick(connect(2, core.PadPlayStation), padPress(2, 0)); a.Pressed != jump || p.Missing(0) || len(p.Lost()) != 0 {
		t.Fatalf("%+v", a)
	}
	// Or the player takes another one, and what was held is let go.
	tick(unplug(2), connect(3, core.PadSwitch))
	tick(connect(2, core.PadPlayStation), padPress(2, 0))
	tick(padPress(3, 1))
	join(0, core.PadDevice(3))
	if a, _ := tick(); a.Released != jump || a.Down != 0 {
		t.Fatalf("%+v", a)
	}
	if err := p.Assign(0, 0); err != nil || p.Devices(0) != 0 {
		t.Fatal(err)
	}
}

// What another player does says nothing about the device of this one.
func TestPlayersLastUsed(t *testing.T) {
	r := newPadRig(t)
	p, err := core.NewPlayers([]byte(padConfig), 2)
	if err != nil {
		t.Fatal(err)
	}
	want := func(d0 core.InputDevice, f0 core.PadFamily, d1 core.InputDevice, f1 core.PadFamily, evs ...core.InputEvent) {
		t.Helper()
		if len(evs) != 0 {
			p.Step(r.step(evs...), core.InputCapture{})
		}
		if d, f := p.LastUsed(0); d != d0 || f != f0 {
			t.Fatalf("player 0 used %v %v, want %v %v", d, f, d0, f0)
		}
		if d, f := p.LastUsed(1); d != d1 || f != f1 {
			t.Fatalf("player 1 used %v %v, want %v %v", d, f, d1, f1)
		}
	}
	kb, pad := core.DeviceKeyboard, core.DeviceGamepad
	ps, xbox, nintendo := core.PadPlayStation, core.PadXbox, core.PadSwitch
	want(kb, 0, kb, 0, connect(1, ps), connect(2, xbox), connect(3, nintendo), padPress(3, 1))
	for i, d := range []core.DeviceSet{core.KeyboardMouse | core.PadDevice(1), core.PadDevice(2) | core.PadDevice(3)} {
		if err := p.Assign(i, d); err != nil {
			t.Fatal(err)
		}
	}
	want(kb, 0, pad, nintendo) // it joined with that press
	want(pad, ps, pad, nintendo, padPress(1, 0))
	want(pad, ps, pad, xbox, padPress(2, 0))
	want(pad, ps, pad, nintendo, padStick(3, 0, 1))
	want(kb, 0, pad, nintendo, press(core.DeviceKeyboard, 44))
	want(core.DeviceTouch, 0, pad, nintendo, press(core.DeviceTouch, 0))
	want(pad, ps, pad, nintendo, padPress(1, 1))
	want(kb, 0, pad, nintendo, unplug(1))
	want(kb, 0, pad, xbox, unplug(3))
}

// Recorded events and the same calls give the same players, which is what a
// replay relies on.
func TestPlayersReplay(t *testing.T) {
	run := func(events [][]core.InputEvent) (out []core.ActionSnapshot, applied [][]core.InputEvent) {
		r := newPadRig(t)
		p, err := core.NewPlayers([]byte(padConfig), 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, evs := range events {
			in := r.step(evs...)
			out = append(out, p.Step(in, core.InputCapture{})...)
			applied = append(applied, append([]core.InputEvent(nil), in.Events()...))
			for _, d := range p.Joining() {
				for i := range p.Len() {
					if p.Devices(i) == 0 {
						if err := p.Assign(i, d); err != nil {
							t.Fatal(err)
						}
						break
					}
				}
			}
		}
		return out, applied
	}
	live, applied := run([][]core.InputEvent{
		{connect(1, 0), connect(2, 1), padPress(1, 0), padPress(2, 0)},
		{padRelease(1, 0), padRelease(2, 0)},
		{padStick(1, 0, .5), padStick(2, 0, -.5), padStick(1, 1, .5), padStick(1, 0, .25), padStick(1, 0, .75), padPress(2, 1)},
		{core.InputEvent{Kind: core.InputFocus}},
		{core.InputEvent{Kind: core.InputFocus, X: 1}, padPress(1, 0)},
		{unplug(1), padPress(2, 0)},
	})
	again, _ := run(applied)
	if !reflect.DeepEqual(live, again) {
		t.Fatalf("live   %+v\nreplay %+v", live, again)
	}
}

// Two sticks report by turns. A long pause must not fill the queue with them
// and lose the release that comes after.
func TestSticksDoNotFillTheQueue(t *testing.T) {
	r := newPadRig(t)
	r.step(padPress(1, 0))
	in := r.app.Input()
	for i := range core.MaxQueuedInput {
		for axis := range uint16(4) {
			in.Push(padStick(1, axis, float32(i%100)/100))
			in.Push(padStick(2, axis, float32(i%90)/100))
		}
	}
	s := r.step(padRelease(1, 0))
	if in.Dropped() != 0 || s.Down(core.DeviceGamepad, 0) || len(s.Events()) > 17 {
		t.Fatalf("%d dropped, %d events", in.Dropped(), len(s.Events()))
	}
	if x := s.PadAxis(1, 3); x != float32((core.MaxQueuedInput-1)%100)/100 {
		t.Fatal("wrong last value", x)
	}
}

// Focus loss releases every controller, and they stay connected.
func TestFocusLossKeepsPads(t *testing.T) {
	r := newPadRig(t)
	r.step(connect(2, core.PadSwitch), padPress(2, 5), padStick(2, 4, 1))
	s := r.step(core.InputEvent{Kind: core.InputFocus})
	if f, ok := s.PadConnected(2); !ok || f != core.PadSwitch || s.PadDown(2, 5) || s.Axis(4) != 0 || !s.Released(core.DeviceGamepad, 5) {
		t.Fatal("wrong state after the focus was lost")
	}
}
