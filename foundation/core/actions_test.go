package core_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestActionMapValidation(t *testing.T) {
	const context = `{"contexts":[{"name":"play","bindings":[%s]}]}`
	const binding = `{"device":"mouse","code":0,"action":"use"}`
	for _, bad := range []string{
		`{}`, `{"contexts":[{"name":"x"},{"name":"x"}]}`,
		`{"contexts":[{"name":"x"}],"move_axes":[0,8]}`,
		`{"contexts":[{"name":"x"}],"move_axes":[1,1]}`,
		`{"contexts":[{"name":"x","enable":true}]}`,
		fmt.Sprintf(context, binding) + "{}",
		fmt.Sprintf(context, binding+","+binding),
		fmt.Sprintf(context, `{"device":"mouse","action":"use"}`),
		fmt.Sprintf(context, `{"device":"keyboard","code":256,"action":"use"}`),
		fmt.Sprintf(context, `{"device":"unknown","code":1,"action":"use"}`),
	} {
		if _, err := core.ParseActionMap([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	var bindings []string
	for i := range 65 {
		bindings = append(bindings, fmt.Sprintf(`{"device":"keyboard","code":%d,"action":"key%d"}`, i, i))
	}
	m, err := core.ParseActionMap([]byte(fmt.Sprintf(context, strings.Join(bindings[:64], ","))))
	if err != nil || m.Action("key63") != 1<<63 {
		t.Fatalf("64 actions: %v", err)
	}
	if _, err := core.ParseActionMap([]byte(fmt.Sprintf(context, strings.Join(bindings, ",")))); err == nil {
		t.Fatal("accepted 65 actions")
	}
}

func TestFirstBinding(t *testing.T) {
	m, err := core.ParseActionMap([]byte(`{
 "contexts":[
 {"name":"overlay","enabled":true,"bindings":[{"device":"keyboard","code":25,"action":"inspect"}]},
 {"name":"menu","enabled":false,"modal":true,"bindings":[{"device":"keyboard","code":40,"action":"accept"}]},
 {"name":"play","enabled":true,"bindings":[
 {"device":"keyboard","code":25,"action":"interact"},
 {"device":"mouse","code":0,"action":"interact"},
 {"device":"keyboard","code":8,"action":"interact"},
 {"device":"keyboard","code":4,"action":"interact"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	check := func(ctx, action string, dev core.InputDevice, code uint16, ok bool) {
		t.Helper()
		got, bound := m.FirstBinding(ctx, action, dev)
		if got != code || bound != ok {
			t.Fatalf("%s %s %s: got %d %v want %d %v", ctx, action, dev, got, bound, code, ok)
		}
	}
	check("play", "interact", core.DeviceKeyboard, 25, true)
	check("", "interact", core.DeviceKeyboard, 8, true)
	check("", "interact", core.DeviceMouse, 0, true)
	check("", "interact", core.DeviceGamepad, 0, false)
	check("play", "interact", 99, 0, false)
	check("bogus", "interact", core.DeviceKeyboard, 0, false)
	check("play", "bogus", core.DeviceKeyboard, 0, false)
	check("menu", "accept", core.DeviceKeyboard, 40, true)
	m.SetContext("menu", true)
	check("", "interact", core.DeviceKeyboard, 0, false)
	check("play", "interact", core.DeviceKeyboard, 25, true)
	check("", "accept", core.DeviceKeyboard, 40, true)
	m.SetContext("menu", false)
	m.SetContext("overlay", false)
	check("", "interact", core.DeviceKeyboard, 25, true)
}

// A finger that the system takes away lets go of its action, and the next one
// presses it again.
func TestActionTouchCancel(t *testing.T) {
	app, _ := inputApp(t)
	m, err := core.ParseActionMap([]byte(`{"contexts":[{"name":"play","enabled":true,"bindings":[{"device":"touch","code":0,"action":"fire"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	fire := m.Action("fire")
	finger := func(kind core.InputKind) core.ActionSnapshot {
		app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceTouch, X: 5, Y: 5})
		step(t, app)
		return m.Step(app.Input().Snapshot(), core.InputCapture{})
	}
	for range 2 {
		if s := finger(core.InputPress); s.Pressed != fire || s.Down != fire {
			t.Fatalf("a finger came down: %+v", s)
		}
		if s := finger(core.InputTouchCancel); s.Released != fire || s.Down != 0 {
			t.Fatalf("the finger was taken away: %+v", s)
		}
	}
}

// A game that goes back to a tick lets go of what was held then, whatever was
// pressed since.
func TestHeldActionsGoBack(t *testing.T) {
	m, err := core.ParseActionMap([]byte(`{"contexts":[{"name":"play","enabled":true,"bindings":[{"device":"keyboard","code":7,"action":"fire"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	in := app.Input()
	tick := func(evs ...core.InputEvent) core.ActionSnapshot {
		t.Helper()
		for _, ev := range evs {
			in.Push(ev)
		}
		app.Clock().RequestTicks(1)
		if err := app.FrameUpdate(0); err != nil {
			t.Fatal(err)
		}
		return m.Step(in.Snapshot(), core.InputCapture{})
	}
	release := core.InputEvent{Kind: core.InputRelease, Code: 7}
	tick(core.InputEvent{Kind: core.InputPress, Code: 7}, core.InputEvent{Kind: core.InputPointer, X: 3, Y: 4})
	input, held := in.SaveSnapshot(), m.Held()
	for range 2 {
		tick(release, core.InputEvent{Kind: core.InputPointer, X: 9, Y: 9}, core.InputEvent{Kind: core.InputConnect, Device: core.DeviceGamepad})
		at := in.Snapshot().Tick()
		in.Rewind(input)
		m.SetHeld(held)
		if x, y := in.Snapshot().Pointer(); x != 3 || y != 4 || !in.Snapshot().Down(core.DeviceKeyboard, 7) || in.Snapshot().Tick() != at {
			t.Errorf("the pointer is at %g, %g in tick %d, want 3, 4 in %d with the button down", x, y, in.Snapshot().Tick(), at)
		}
		if a := tick(release); a.Released != m.Action("fire") || !in.Snapshot().Released(core.DeviceKeyboard, 7) {
			t.Errorf("released %b, want fire", a.Released)
		}
	}
}
