package gamepreview

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/foundation/core"
)

// A game that starts, or starts again after a build, learns which gamepads are
// there and what they hold.
func TestPadsReachTheGame(t *testing.T) {
	h := &Host{}
	pad := func(kind core.InputKind, n uint8, code uint16, x float32) core.InputEvent {
		ev := core.InputEvent{Kind: kind, Device: core.DeviceGamepad, Pad: n, Code: code, X: x}
		h.Input(ev)
		return ev
	}
	one := pad(core.InputConnect, 1, 0, 1)
	two := pad(core.InputConnect, 2, 0, 0)
	pad(core.InputPress, 1, 0, 0)
	held := pad(core.InputPress, 2, 0, 0)
	pad(core.InputRelease, 1, 0, 0)       // the other one still holds it
	stick := pad(core.InputAxis, 1, 1, 1) // it says nothing more while it stays there
	pad(core.InputAxis, 2, 4, .5)
	trigger := pad(core.InputAxis, 2, 4, 1)
	pad(core.InputAxis, 2, 0, 1)
	pad(core.InputAxis, 2, 0, 0)
	h.resync()
	if want := []core.InputEvent{{Kind: core.InputReset}, one, two, stick, trigger, held}; !slices.Equal(h.pending, want) {
		t.Fatalf("%+v", h.pending)
	}
	pad(core.InputDisconnect, 2, 0, 0)
	h.resync()
	if want := []core.InputEvent{{Kind: core.InputReset}, one, stick}; !slices.Equal(h.pending, want) {
		t.Fatalf("%+v", h.pending)
	}
	h.Input(core.InputEvent{Kind: core.InputFocus})
	h.resync()
	if want := []core.InputEvent{{Kind: core.InputReset}, one}; !slices.Equal(h.pending, want) {
		t.Fatalf("%+v", h.pending)
	}
	// The sticks move on while the game is paused.
	h.pending = nil
	for i := range 2 * framepipe.MaxEvents {
		pad(core.InputAxis, 1, uint16(i%4), float32(i))
	}
	if len(h.pending) != 4 || h.pending[3].X != 2*framepipe.MaxEvents-1 {
		t.Fatalf("%d events", len(h.pending))
	}
}

// A finger that the system took away does not come back when the game starts
// again.
func TestCancelledTouchIsNotHeld(t *testing.T) {
	h := &Host{}
	for _, kind := range []core.InputKind{core.InputPress, core.InputTouchCancel} {
		h.Input(core.InputEvent{Kind: kind, Device: core.DeviceTouch})
	}
	h.resync()
	if want := []core.InputEvent{{Kind: core.InputReset}}; !slices.Equal(h.pending, want) {
		t.Fatalf("%+v", h.pending)
	}
}
