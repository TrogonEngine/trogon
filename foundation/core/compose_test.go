package core

import (
	"testing"
	"time"
)

func TestComposeEventsRoundTrip(t *testing.T) {
	var c Composition
	if c.Apply(InputEvent{Kind: InputText, Device: DeviceKeyboard, X: 'a'}) != ComposeNone || c.Active {
		t.Fatal("text event changed the composition")
	}
	for _, ev := range ComposeEvents("給水", 3, 6) {
		if !ev.valid() {
			t.Fatalf("invalid event %+v", ev)
		}
		c.Apply(ev)
	}
	if !c.Active || c.Text != "給水" {
		t.Fatalf("composition %+v", c)
	}
	if s, e, shown := c.Cursor(); s != 3 || e != 6 || !shown {
		t.Fatalf("cursor %d %d %v", s, e, shown)
	}
	// A new preedit replaces the old one; a hidden cursor sits at the end.
	for _, ev := range ComposeEvents("ぽ", -1, -1) {
		c.Apply(ev)
	}
	if s, e, shown := c.Cursor(); c.Text != "ぽ" || s != 3 || e != 3 || shown {
		t.Fatalf("hidden cursor: %+v %d %d %v", c, s, e, shown)
	}
	// A cursor beyond the text is clamped.
	c = Composition{Active: true, Text: "a", CursorStart: 5, CursorEnd: 9}
	if s, e, _ := c.Cursor(); s != 1 || e != 1 {
		t.Fatalf("clamped cursor %d %d", s, e)
	}
	for _, code := range []ComposeCode{ComposeEnd, ComposeCancel} {
		c = Composition{Active: true, Text: "x"}
		if got := c.Apply(InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(code)}); got != code || c.Active || c.Text != "" {
			t.Fatalf("code %d: %+v", code, c)
		}
	}
	// Runes without a begin, and deletes, leave the composition alone.
	c = Composition{}
	c.Apply(InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(ComposeRune), X: 'x'})
	if got := c.Apply(InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(ComposeDelete), X: 1}); got != ComposeDelete || c.Text != "" {
		t.Fatalf("rune without begin or delete changed %+v", c)
	}
	if InputCompose.String() != "InputCompose" {
		t.Fatal(InputCompose.String())
	}
}

func TestComposeValidity(t *testing.T) {
	ev := func(code ComposeCode, x, y float32) InputEvent {
		return InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(code), X: x, Y: y}
	}
	for _, tc := range []struct {
		ev   InputEvent
		want bool
	}{
		{ev(ComposeBegin, 0, 3), true},
		{ev(ComposeBegin, -1, -1), true},
		{ev(ComposeBegin, -1, 2), false},
		{ev(ComposeBegin, 3, 1), false},
		{ev(ComposeBegin, 0.5, 1), false},
		{ev(ComposeRune, 0x4e00, 0), true},
		{ev(ComposeRune, 0xd800, 0), false},
		{ev(ComposeRune, -1, 0), false},
		{ev(ComposeEnd, 0, 0), true},
		{ev(ComposeCancel, 0, 0), true},
		{ev(ComposeDelete, 3, 0), true},
		{ev(ComposeDelete, -1, 0), false},
		{ev(composeCodes, 0, 0), false},
		{InputEvent{Kind: InputCompose, Device: DeviceMouse}, false},
	} {
		if got := tc.ev.valid(); got != tc.want {
			t.Errorf("%+v valid %v, want %v", tc.ev, got, tc.want)
		}
	}
}

// TestComposeThroughInput checks that compose events reach the snapshot in
// order, uncoalesced, with no key state.
func TestComposeThroughInput(t *testing.T) {
	var in Input
	evs := append(ComposeEvents("きゅう", 9, 9), InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(ComposeEnd)})
	for _, r := range "給水" {
		evs = append(evs, InputEvent{Kind: InputText, Device: DeviceKeyboard, X: float32(r)})
	}
	now := time.Now()
	for _, ev := range evs {
		in.PushAt(ev, now)
	}
	in.PushAt(InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: 99}, now) // dropped
	in.tick(1)
	got := in.snap.Events()
	if len(got) != len(evs) {
		t.Fatalf("%d events, want %d: %+v", len(got), len(evs), got)
	}
	var c Composition
	text := ""
	for i, ev := range got {
		if ev.Kind != evs[i].Kind || ev.Code != evs[i].Code || ev.X != evs[i].X {
			t.Fatalf("event %d: %+v, want %+v", i, ev, evs[i])
		}
		if c.Apply(ev) == ComposeNone && ev.Kind == InputText {
			text += string(rune(ev.X))
		}
	}
	if c.Active || text != "給水" {
		t.Fatalf("composition %+v, text %q", c, text)
	}
}
