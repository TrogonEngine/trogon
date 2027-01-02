package core_test

import (
	"bytes"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func stickAxis(code uint16, value float32) core.InputEvent {
	return core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: code, X: value}
}

func TestStickResponse(t *testing.T) {
	app, _ := inputApp(t)
	m := actionMap(t)
	check := func(x, y, curve, wantX, wantY float32) {
		t.Helper()
		if err := m.SetMoveResponse(core.StickResponse{DeadZone: .25, Curve: curve}); err != nil {
			t.Fatal(err)
		}
		app.Input().Push(stickAxis(0, x))
		app.Input().Push(stickAxis(1, y))
		step(t, app)
		got := m.Step(app.Input().Snapshot(), core.InputCapture{})
		if math.Abs(float64(got.MoveX-wantX)) > 1e-6 || math.Abs(float64(got.MoveY-wantY)) > 1e-6 {
			t.Fatalf("(%g,%g) curve %g: got (%g,%g), want (%g,%g)", x, y, curve, got.MoveX, got.MoveY, wantX, wantY)
		}
	}
	check(.25, 0, 0, 0, 0)
	check(.125, .125, 0, 0, 0)
	check(.625, 0, 0, .5, 0)
	check(0, -.625, 1, 0, .125)
	check(-.625, 0, .5, -.3125, 0)
	check(.375, -.5, 0, .3, .4)
	check(1, 1, 1, .70710677, -.70710677)
	// Dead zones apply only to the stick. They must not slow a keyboard.
	app.Input().Push(press(core.DeviceKeyboard, keyW))
	check(.1, .1, 1, 0, 1)
	if n := testing.AllocsPerRun(1000, func() { m.Step(app.Input().Snapshot(), core.InputCapture{}) }); n != 0 {
		t.Fatalf("stick processing allocated %.1f times per tick", n)
	}
}

func TestStickProfile(t *testing.T) {
	const defaults = `{"move_axes":[4,2],"move_response":{"dead_zone":0.1,"curve":0.25},"contexts":[{"name":"play","enabled":true}]}`
	m, err := core.ParseActionMap([]byte(defaults))
	if err != nil {
		t.Fatal(err)
	}
	base := core.StickResponse{DeadZone: .1, Curve: .25}
	if m.MoveResponse() != base {
		t.Fatal(m.MoveResponse())
	}
	for _, bad := range []core.StickResponse{
		{DeadZone: -.1}, {DeadZone: 1}, {DeadZone: float32(math.NaN())}, {Curve: -1}, {Curve: 1.1}, {Curve: float32(math.Inf(1))},
	} {
		if m.SetMoveResponse(bad) == nil || m.MoveResponse() != base {
			t.Fatal("accepted or partially applied", bad)
		}
	}
	for _, bad := range []string{
		`{"contexts":[{"name":"play"}],"move_response":{"curve":1}}`,
		`{"contexts":[{"name":"play"}],"move_axes":[0,1],"move_response":{"dead_zone":1}}`,
	} {
		if _, err := core.ParseActionMap([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	// Overriding a nonzero default with a raw response must survive saving.
	if err := m.SetMoveResponse(core.StickResponse{}); err != nil {
		t.Fatal(err)
	}
	override, err := m.MarshalProfile()
	if err != nil {
		t.Fatal(err)
	}
	m.ResetProfile()
	if m.MoveResponse() != base {
		t.Fatal("reset lost response defaults")
	}
	if err := m.LoadProfile(override); err != nil || m.MoveResponse() != (core.StickResponse{}) {
		t.Fatal(err, m.MoveResponse())
	}
	for _, bad := range []string{
		`null`, `{}`, `{"bindings":[]} {}`, `{"bindings":[],"bindings":[]}`,
		`{"bindings":[],"move_response":{"curve":1.1}}`,
		`{"move_response":{"curve":1},"bindings":[{"action":"missing","context":"play","device":"mouse","code":1}]}`,
	} {
		if err := m.LoadProfile([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
		if got, err := m.MarshalProfile(); err != nil || !bytes.Equal(got, override) {
			t.Fatal("partial update", string(got), err)
		}
	}
}

func TestStickCaptureAndReplay(t *testing.T) {
	live, _ := inputApp(t)
	replay, _ := inputApp(t)
	m, n := actionMap(t), actionMap(t)
	if err := m.SetMoveResponse(core.StickResponse{DeadZone: .25}); err != nil {
		t.Fatal(err)
	}
	if err := m.Rebind(m.Bindings("play")[1].ID, core.InputButton{Device: core.DeviceKeyboard, Code: keyB}); err != nil {
		t.Fatal(err)
	}
	profile, err := m.MarshalProfile()
	if err != nil {
		t.Fatal(err)
	}
	if err := n.LoadProfile(profile); err != nil {
		t.Fatal(err)
	}
	var capture core.InputCapture
	check := func(wantX, wantY float32, events ...core.InputEvent) {
		t.Helper()
		for _, event := range events {
			if !live.Input().Push(event) {
				t.Fatal(event)
			}
		}
		step(t, live)
		got := m.Step(live.Input().Snapshot(), capture)
		for _, event := range live.Input().Snapshot().Events() {
			event.Source = core.SourceReplay
			if !replay.Input().Push(event) {
				t.Fatal(event)
			}
		}
		step(t, replay)
		again := n.Step(replay.Input().Snapshot(), capture)
		if got != again || got.MoveX != wantX || got.MoveY != wantY {
			t.Fatalf("wanted (%g,%g), got %+v, replay %+v", wantX, wantY, got, again)
		}
	}
	check(1, 0, stickAxis(0, 1))
	m.SetContext("menu", true)
	n.SetContext("menu", true)
	check(0, 0)
	m.SetContext("menu", false)
	n.SetContext("menu", false)
	check(0, 0, stickAxis(1, -1))
	check(0, 0, stickAxis(0, .1))
	check(0, 0, stickAxis(1, 0))
	check(1, 0, stickAxis(0, 1))
	capture.Gamepad = true
	check(0, 0)
	capture.Gamepad = false
	// A brief neutral sample followed by a fresh push in the same tick.
	check(.5, 0, stickAxis(0, -.8), stickAxis(0, .125), stickAxis(0, -.5), stickAxis(0, .625))
	evs := live.Input().Snapshot().Events()
	if len(evs) != 2 || evs[0].X != .125 || evs[1].X != .625 {
		t.Fatal(evs)
	}
	check(0, 0, core.InputEvent{Kind: core.InputFocus})
	check(0, 0, core.InputEvent{Kind: core.InputFocus, X: 1}, stickAxis(0, .625))
	check(.5, 0, stickAxis(0, 0), stickAxis(0, .625))
	check(0, 0, core.InputEvent{Kind: core.InputReset})
	check(0, 1, press(core.DeviceKeyboard, keyB))
	check(0, 0, release(core.DeviceKeyboard, keyB))
}

func TestAxisBurstPreservesClosestAndLast(t *testing.T) {
	app, _ := inputApp(t)
	for _, tc := range []struct{ in, want []float32 }{
		{[]float32{.8, .5, .1}, []float32{.1}},
		{[]float32{-.1, -.6, .05, .8}, []float32{.05, .8}},
		{[]float32{.1, .9, -.8, 0}, []float32{0}},
		{[]float32{0, .7, 0, 1}, []float32{0, 1}},
	} {
		for _, x := range tc.in {
			app.Input().Push(stickAxis(3, x))
		}
		step(t, app)
		var got []float32
		for _, ev := range app.Input().Snapshot().Events() {
			got = append(got, ev.X)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("samples %v became %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestAxisBurstPreservesTimestamp(t *testing.T) {
	app, _ := inputApp(t)
	in := app.Input()
	at := time.Unix(100, 0)
	in.Push(stickAxis(0, .25))
	in.PushAt(stickAxis(0, .75), at)
	in.PushAt(stickAxis(0, .125), at.Add(time.Millisecond))
	if in.Push(stickAxis(0, float32(math.NaN()))) {
		t.Fatal("invalid sample overwrote a valid axis")
	}
	step(t, app)
	s := in.Snapshot()
	if got := s.Events(); len(got) != 1 || got[0].X != .125 {
		t.Fatal(got)
	}
	if stamp := in.TakeStamp(s.Tick()); stamp.At != at || stamp.Tick != s.Tick() {
		t.Fatal(stamp)
	}
}
