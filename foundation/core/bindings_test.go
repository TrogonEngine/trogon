package core_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

const controls = `{
 "move_axes":[0,1],
 "contexts":[
 {"name":"menu","modal":true,"bindings":[
   {"action":"close","device":"keyboard","code":41,"locked":true},
   {"action":"select","device":"gamepad","code":0}]},
 {"name":"play","enabled":true,"bindings":[
   {"action":"jump","device":"keyboard","code":4},
   {"action":"move.forward","device":"keyboard","code":26},
   {"action":"jump","device":"gamepad","code":0},
   {"action":"use","device":"mouse","code":0},
   {"action":"pause","device":"keyboard","code":41,"locked":true}]}]}`

func actionMap(t testing.TB) *core.ActionMap {
	t.Helper()
	m, err := core.ParseActionMap([]byte(controls))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRebindConflictAndSwap(t *testing.T) {
	m := actionMap(t)
	jump, forward := m.Action("jump"), m.Action("move.forward")
	all := m.Bindings("")
	rows := m.Bindings("play")
	if len(all) != 7 || len(rows) != 5 || len(m.Bindings("unknown")) != 0 || !all[0].Locked {
		t.Fatalf("unexpected bindings: %+v", all)
	}
	if id := rows[2].ID; id.Context != "play" || id.Action != "jump" || id.Slot != 1 {
		t.Fatal(id)
	}
	rows[0].Button.Code = 42
	if !slices.Equal(m.Bindings(""), all) {
		t.Fatal("editing a returned row changed the map")
	}
	var conflict *core.BindingConflict
	err := m.Rebind(rows[2].ID, rows[3].Button)
	if !errors.As(err, &conflict) || conflict.Existing != rows[3] {
		t.Fatalf("expected the mouse binding, got %v", err)
	}
	if !slices.Equal(m.Bindings(""), all) {
		t.Fatal("canceling would lose a binding")
	}
	if err := m.SwapBindings(rows[2].ID, conflict.Existing.ID); err != nil {
		t.Fatal(err)
	}
	if code, ok := m.FirstBinding("", "jump", core.DeviceMouse); !ok || code != 0 {
		t.Fatal("primary mouse button did not move to jump")
	}
	if _, ok := m.FirstBinding("play", "jump", core.DeviceGamepad); ok {
		t.Fatal("old gamepad button still bound")
	}
	if code, ok := m.FirstBinding("play", "jump", core.DeviceKeyboard); !ok || code != keyA {
		t.Fatal("secondary binding changed the primary")
	}
	m.SetContext("menu", true)
	if _, ok := m.FirstBinding("", "use", core.DeviceGamepad); ok {
		t.Fatal("game input leaked through the modal")
	}
	if code, ok := m.FirstBinding("", "select", core.DeviceGamepad); !ok || code != 0 {
		t.Fatal("editing play changed a menu button")
	}
	m.ResetProfile()
	if !slices.Equal(m.Bindings(""), all) || jump != m.Action("jump") || forward != m.Action("move.forward") {
		t.Fatal("defaults or action masks changed")
	}
	if _, ok := m.FirstBinding("", "select", core.DeviceGamepad); !ok {
		t.Fatal("reset closed the menu")
	}
}

func TestRebindGuardrails(t *testing.T) {
	m := actionMap(t)
	all := m.Bindings("")
	play := m.Bindings("play")
	key := core.InputButton{Device: core.DeviceKeyboard, Code: keyB}
	for i, err := range []error{
		m.Rebind(core.BindingID{}, key),
		m.Rebind(core.BindingID{Context: "play", Action: "jump", Slot: 2}, key),
		m.Rebind(play[4].ID, key),
		m.Rebind(play[0].ID, play[4].Button),
		m.Rebind(play[0].ID, core.InputButton{Device: 99}),
		m.Rebind(play[0].ID, core.InputButton{Code: core.InputCodes}),
		m.SwapBindings(play[0].ID, play[4].ID),
		m.SwapBindings(play[0].ID, all[1].ID),
	} {
		if err == nil {
			t.Errorf("accepted invalid edit %d", i)
		}
	}
	if !slices.Equal(m.Bindings(""), all) {
		t.Fatal("invalid edit changed bindings")
	}
}

func TestBindingOverrides(t *testing.T) {
	m := actionMap(t)
	slots := m.Bindings("play")
	// Three-way rotation cannot be loaded by making one assignment at a time.
	for _, i := range []int{1, 3} {
		if err := m.SwapBindings(slots[0].ID, slots[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Rebind(slots[2].ID, core.InputButton{Device: core.DeviceKeyboard, Code: keyB}); err != nil {
		t.Fatal(err)
	}
	data, err := m.MarshalProfile()
	if err != nil || bytes.Contains(data, []byte("pause")) {
		t.Fatalf("save: %s %v", data, err)
	}
	fresh := actionMap(t)
	fresh.SetContext("menu", true)
	if err := fresh.LoadProfile(data); err != nil {
		t.Fatal(err)
	}
	again, err := fresh.MarshalProfile()
	if err != nil || !bytes.Equal(again, data) || !slices.Equal(fresh.Bindings(""), m.Bindings("")) {
		t.Fatalf("round trip: %s %v", again, err)
	}
	if _, ok := fresh.FirstBinding("", "close", core.DeviceKeyboard); !ok {
		t.Fatal("loading changed the active context")
	}
	if code, ok := fresh.FirstBinding("play", "jump", core.DeviceMouse); !ok || code != 0 {
		t.Fatal("mouse button zero lost")
	}
	want := fresh.Bindings("")
	const valid = `{"context":"play","action":"jump","slot":0,"device":"keyboard","code":5}`
	invalidCurve := `{"bindings":[` + valid + `],"move_response":{"curve":2}}`
	if fresh.LoadProfile([]byte(invalidCurve)) == nil || !slices.Equal(fresh.Bindings(""), want) {
		t.Fatal("invalid curve accepted or partially applied")
	}
	for _, bad := range []string{
		`null`, `{}`, `[] []`, `[`, `[null]`, `[` + valid + `,` + valid + `]`,
		`[{"context":"play","action":"jump","slot":0,"device":"mouse"}]`,
		`[{"context":"play","action":"jump","slot":0,"device":"mouse","code":0}]`,
		`[{"context":"play","action":"jump","slot":0,"device":"keyboard","code":41}]`,
		`[{"context":"play","action":"jump","slot":-1,"device":"keyboard","code":20}]`,
		`[{"context":"play","action":"jump","device":"keyboard","code":256}]`,
		`[{"context":"play","action":"jump","device":"wheel","code":5}]`,
		`[{"context":"play","action":"jump","device":"gamepad","code":5,"ignored":1}]`,
		`[` + valid + `,{"context":"menu","action":"close","device":"keyboard","code":5}]`,
		`[` + valid + `,{"context":"play","action":"removed","device":"mouse","code":1}]`,
	} {
		if fresh.LoadProfile([]byte(`{"bindings":`+bad+`}`)) == nil || !slices.Equal(fresh.Bindings(""), want) {
			t.Fatalf("bad profile accepted or partially applied: %s", bad)
		}
	}
	if err := fresh.LoadProfile([]byte(`{"bindings":[]}`)); err != nil || !slices.Equal(fresh.Bindings("play"), slots) {
		t.Fatalf("empty profile did not restore defaults: %v", err)
	}
	if empty, err := fresh.MarshalProfile(); err != nil || string(empty) != `{"bindings":[]}` {
		t.Fatalf("empty profile: %s %v", empty, err)
	}
}

func TestRebindDuringHold(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	m := actionMap(t)
	next := func(events ...core.InputEvent) core.ActionSnapshot {
		t.Helper()
		for _, event := range events {
			if !app.Input().Push(event) {
				t.Fatal(event)
			}
		}
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		return m.Step(app.Input().Snapshot(), core.InputCapture{})
	}
	a, w := press(core.DeviceKeyboard, keyA), press(core.DeviceKeyboard, keyW)
	pad := press(core.DeviceGamepad, 0)
	jump, forward := m.Action("jump"), m.Action("move.forward")
	slots := m.Bindings("play")
	if s := next(a, w, pad); s.Down != jump|forward || s.MoveY != 1 {
		t.Fatal(s)
	}
	if err := m.SwapBindings(slots[0].ID, slots[1].ID); err != nil {
		t.Fatal(err)
	}
	// The pad still owns jump. Repeated keys cannot transfer a hold.
	if s := next(a, w); s.Released != forward || s.Pressed != 0 || s.Down != jump || s.MoveY != 0 {
		t.Fatal(s)
	}
	if s := next(release(core.DeviceGamepad, 0), a, w); s.Released != jump || s.Pressed|s.Down != 0 {
		t.Fatal(s)
	}
	if s := next(release(core.DeviceKeyboard, keyA), a); s.Pressed != forward || s.Down != forward || s.MoveY != 1 {
		t.Fatal(s)
	}
	if err := m.LoadProfile([]byte(`{"bindings":[]}`)); err != nil {
		t.Fatal(err)
	}
	if s := next(); s.Released != forward || s.Down|s.Pressed != 0 {
		t.Fatal(s)
	}
	if s := next(release(core.DeviceKeyboard, keyW), w, release(core.DeviceKeyboard, keyW)); s.Pressed != forward || s.Released != forward || s.Down != 0 {
		t.Fatal(s)
	}
}

func ExampleActionMap_Rebind() {
	m, err := core.ParseActionMap([]byte(`{"contexts":[{"name":"play","enabled":true,"bindings":[
		{"action":"jump","device":"keyboard","code":44},
		{"action":"use","device":"keyboard","code":8}
	]}]}`))
	if err != nil {
		panic(err)
	}
	jump := core.BindingID{Context: "play", Action: "jump"}
	err = m.Rebind(jump, core.InputButton{Device: core.DeviceKeyboard, Code: 8})
	var conflict *core.BindingConflict
	if errors.As(err, &conflict) && !conflict.Existing.Locked {
		// The player confirmed the swap.
		err = m.SwapBindings(jump, conflict.Existing.ID)
	}
	if err != nil {
		panic(err)
	}
	fmt.Println(m.FirstBinding("play", "jump", core.DeviceKeyboard))
	fmt.Println(m.FirstBinding("play", "use", core.DeviceKeyboard))
	// Output:
	// 8 true
	// 44 true
}
