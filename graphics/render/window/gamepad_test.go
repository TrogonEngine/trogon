package window

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/platform/input"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// The platform's numbers are the engine's.
func TestPadCodes(t *testing.T) {
	for b, code := range map[input.GamepadButton]uint16{
		input.GamepadButtonSouth: platform.PadSouth, input.GamepadButtonEast: platform.PadEast,
		input.GamepadButtonWest: platform.PadWest, input.GamepadButtonNorth: platform.PadNorth,
		input.GamepadButtonLeftShoulder: platform.PadLB, input.GamepadButtonRightShoulder: platform.PadRB,
		input.GamepadButtonLeftTrigger: platform.PadLT, input.GamepadButtonRightTrigger: platform.PadRT,
		input.GamepadButtonBack: platform.PadBack, input.GamepadButtonStart: platform.PadStart,
		input.GamepadButtonLeftStick: platform.PadLeftStick, input.GamepadButtonRightStick: platform.PadRightStick,
		input.GamepadButtonDPadUp: platform.PadUp, input.GamepadButtonDPadDown: platform.PadDown,
		input.GamepadButtonDPadLeft: platform.PadLeft, input.GamepadButtonDPadRight: platform.PadRight,
		input.GamepadButtonGuide: platform.PadGuide,
	} {
		if uint16(b) != code {
			t.Errorf("button %d has code %d", b, code)
		}
		for _, f := range []input.GamepadFamily{input.GamepadFamilyXbox, input.GamepadFamilyPlayStation, input.GamepadFamilySwitch} {
			if got, want := platform.PadLabel(family(f), code), b.Label(f); got != want || got == "" {
				t.Errorf("button %d of %s is %q, want %q", b, f, got, want)
			}
		}
	}
	axes := [input.GamepadAxisCount]int{platform.PadLeftX, platform.PadLeftY, platform.PadRightX, platform.PadRightY, platform.PadLeftTrigger, platform.PadRightTrigger}
	for a, code := range axes {
		if a != code {
			t.Errorf("axis %d has code %d", a, code)
		}
	}
	if platform.PadLabel(core.PadXbox, 17) != "" || platform.PadLabel(core.PadXbox, 200) != "" || platform.PadLabel(99, 0) != "A" {
		t.Error("a label for no button")
	}
}

// padBench plays the platform for the window's controller code.
type padBench struct {
	*testing.T
	pads
	known map[input.GamepadID]input.GamepadInfo
	log   []string
	full  bool // the queue takes nothing
}

func newPadBench(t *testing.T) *padBench {
	b := &padBench{T: t, known: map[input.GamepadID]input.GamepadInfo{}}
	b.pads = pads{
		deadZone: input.DefaultGamepadDeadzone,
		info:     func(id input.GamepadID) (input.GamepadInfo, bool) { i, ok := b.known[id]; return i, ok },
		push: func(ev core.InputEvent, _ time.Time) bool {
			if b.full {
				return false
			}
			if !new(core.Input).Push(ev) {
				t.Errorf("core refuses %+v", ev)
			}
			switch ev.Kind {
			case core.InputPress:
				b.log = append(b.log, fmt.Sprintf("%d+%d", ev.Pad, ev.Code))
			case core.InputRelease:
				b.log = append(b.log, fmt.Sprintf("%d-%d", ev.Pad, ev.Code))
			case core.InputAxis:
				b.log = append(b.log, fmt.Sprintf("%d:%d=%.2f", ev.Pad, ev.Code, ev.X))
			case core.InputConnect:
				b.log = append(b.log, fmt.Sprintf("%d on %s", ev.Pad, core.PadFamily(ev.X)))
			case core.InputDisconnect:
				b.log = append(b.log, fmt.Sprintf("%d off", ev.Pad))
			}
			return true
		},
	}
	return b
}

func (b *padBench) plug(id input.GamepadID, guid string, f input.GamepadFamily) {
	b.known[id] = input.GamepadInfo{Name: guid, GUID: guid, Family: f}
	b.event(input.GamepadEvent{Kind: input.GamepadConnected, ID: id})
}

func (b *padBench) unplug(id input.GamepadID) {
	b.event(input.GamepadEvent{Kind: input.GamepadDisconnected, ID: id})
}

func (b *padBench) button(id input.GamepadID, code input.GamepadButton, down bool) {
	k := input.GamepadButtonUp
	if down {
		k = input.GamepadButtonDown
	}
	b.event(input.GamepadEvent{Kind: k, ID: id, Button: code})
}

func (b *padBench) axis(id input.GamepadID, a input.GamepadAxis, v float32) {
	b.event(input.GamepadEvent{Kind: input.GamepadAxisMotion, ID: id, Axis: a, Value: v})
}

// frame ends a frame and checks what the game got.
func (b *padBench) frame(want string) {
	b.Helper()
	b.flush()
	if got := strings.Join(b.log, " "); got != want {
		b.Fatalf("got  %s\nwant %s", got, want)
	}
	b.log = nil
}

func TestPadInput(t *testing.T) {
	b := newPadBench(t)
	b.plug(7, "sense", input.GamepadFamilyPlayStation)
	b.frame("1 on PlayStation")
	b.button(7, input.GamepadButtonSouth, true)
	b.button(7, input.GamepadButtonSouth, false)
	b.frame("1+0 1-0") // a tap within a frame
	b.axis(7, input.GamepadAxisLeftX, .1)
	b.axis(7, input.GamepadAxisRightTrigger, .04)
	b.frame("") // a worn stick and trigger
	b.axis(7, input.GamepadAxisLeftX, 1)
	b.axis(7, input.GamepadAxisLeftY, .1)
	b.frame("1+23 1:0=1.00 1:1=0.10") // right, as a menu wants it
	b.axis(7, input.GamepadAxisLeftX, .3)
	b.axis(7, input.GamepadAxisRightTrigger, 1)
	b.button(7, input.GamepadButtonRightTrigger, true)
	b.frame("1+7 1-23 1:0=0.21 1:1=0.07 1:5=1.00")
	b.unplug(7)
	b.unplug(7)
	b.frame("1-7 1:0=0.00 1:1=0.00 1:5=0.00 1 off")
	b.button(7, input.GamepadButtonSouth, true)
	b.frame("")
}

// What is held when a controller connects, or when the window gets the focus
// back, does nothing until it is let go.
func TestPadWaitsForNeutral(t *testing.T) {
	b := newPadBench(t)
	b.plug(1, "x", input.GamepadFamilyXbox)
	b.button(1, input.GamepadButtonSouth, true)
	b.button(1, input.GamepadButtonBack, true)
	b.axis(1, input.GamepadAxisRightX, 1)
	b.frame("1 on Xbox")
	b.button(1, input.GamepadButtonEast, true) // a new press counts
	b.axis(1, input.GamepadAxisRightX, .9)
	b.frame("1+1")
	b.button(1, input.GamepadButtonSouth, false)
	b.axis(1, input.GamepadAxisRightX, 0)
	b.frame("")
	b.button(1, input.GamepadButtonSouth, true)
	b.axis(1, input.GamepadAxisRightX, 1)
	b.axis(1, input.GamepadAxisLeftTrigger, 1)
	b.frame("1+0 1:2=1.00 1:4=1.00")

	b.setFocus(false)
	b.frame("1-0 1-1 1:2=0.00 1:4=0.00")
	b.button(1, input.GamepadButtonEast, false)
	b.button(1, input.GamepadButtonNorth, true) // while another program has the focus
	b.frame("")
	b.setFocus(true)
	b.frame("")
	b.button(1, input.GamepadButtonEast, true)
	b.button(1, input.GamepadButtonNorth, false)
	b.button(1, input.GamepadButtonNorth, true)
	b.axis(1, input.GamepadAxisRightX, 0)
	b.axis(1, input.GamepadAxisLeftTrigger, 0)
	b.frame("1+1 1+3")
	b.axis(1, input.GamepadAxisRightX, -1)
	b.axis(1, input.GamepadAxisLeftTrigger, 1)
	b.frame("1:2=-1.00 1:4=1.00")
}

// A controller that comes back gets the number it had, so its player goes on.
func TestPadNumbers(t *testing.T) {
	b := newPadBench(t)
	b.plug(1, "a", input.GamepadFamilyXbox)
	b.plug(2, "b", input.GamepadFamilySwitch)
	b.unplug(1)
	b.unplug(2)
	b.plug(3, "b", input.GamepadFamilySwitch)
	b.plug(4, "c", input.GamepadFamilyXbox) // another model takes a new number
	b.plug(5, "a", input.GamepadFamilyXbox)
	b.frame("1 on Xbox 2 on Switch 1 off 2 off 2 on Switch 3 on Xbox 1 on Xbox")
	b.plug(5, "a", input.GamepadFamilyXbox) // twice
	b.unplug(4)
	for id := input.GamepadID(6); id < 13; id++ { // two more than there is place for
		b.plug(id, fmt.Sprint(id), input.GamepadFamilyXbox)
	}
	b.frame("3 off 4 on Xbox 5 on Xbox 6 on Xbox 7 on Xbox 8 on Xbox 3 on Xbox")
	b.close()
	b.frame("1 off 2 off 3 off 4 off 5 off 6 off 7 off 8 off")
}

// What a full queue refuses comes with the first frame that has room.
func TestPadFullQueue(t *testing.T) {
	b := newPadBench(t)
	b.plug(1, "a", input.GamepadFamilyXbox)
	b.plug(2, "b", input.GamepadFamilySwitch)
	b.frame("1 on Xbox 2 on Switch")
	b.button(1, input.GamepadButtonSouth, true)
	b.axis(1, input.GamepadAxisLeftX, 1)
	b.button(2, input.GamepadButtonEast, true)
	b.frame("1+0 2+1 1+23 1:0=1.00")

	b.full = true
	b.button(1, input.GamepadButtonSouth, false)
	b.axis(1, input.GamepadAxisLeftX, 0)
	b.button(1, input.GamepadButtonNorth, true)
	b.button(1, input.GamepadButtonWest, true) // a tap that is over by then
	b.button(1, input.GamepadButtonWest, false)
	b.unplug(2)
	b.plug(3, "c", input.GamepadFamilyPlayStation)
	b.frame("")
	b.frame("")
	b.full = false
	b.frame("1-0 1+3 1-23 1:0=0.00 2 off 3 on PlayStation")
	b.frame("")

	// It leaves and comes back in the meantime, and lets go of all.
	b.button(3, input.GamepadButtonSouth, true)
	b.frame("3+0")
	b.full = true
	b.unplug(3)
	b.plug(4, "c", input.GamepadFamilyPlayStation)
	b.frame("")
	b.full = false
	b.frame("3 off 3 on PlayStation")

	// Nobody hears of one that was there only while the queue was full.
	b.full = true
	b.plug(5, "d", input.GamepadFamilyXbox)
	b.button(5, input.GamepadButtonSouth, true)
	b.unplug(5)
	b.setFocus(false)
	b.full = false
	b.frame("1-3")
}

// A button and a stick that were let go during a long pause are up after it.
func TestPadUpAfterPause(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	in, p := app.Input(), NewPlugin(Config{})
	p.bindGamepads(in)
	frame := func() (down bool, x float32) {
		t.Helper()
		p.pads.flush()
		if err := app.FrameUpdate(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		s := in.Snapshot()
		return s.Down(core.DeviceGamepad, platform.PadSouth), s.Axis(platform.PadLeftX)
	}
	p.pads.event(input.GamepadEvent{Kind: input.GamepadConnected, ID: 1})
	frame()
	p.pads.event(input.GamepadEvent{Kind: input.GamepadButtonDown, ID: 1, Button: input.GamepadButtonSouth})
	p.pads.event(input.GamepadEvent{Kind: input.GamepadAxisMotion, ID: 1, Axis: input.GamepadAxisLeftX, Value: 1})
	if down, x := frame(); !down || x != 1 {
		t.Fatalf("down %v, stick at %v", down, x)
	}
	for range core.MaxQueuedInput {
		in.Push(core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: 'a'})
	}
	p.pads.event(input.GamepadEvent{Kind: input.GamepadButtonUp, ID: 1, Button: input.GamepadButtonSouth})
	p.pads.event(input.GamepadEvent{Kind: input.GamepadAxisMotion, ID: 1, Axis: input.GamepadAxisLeftX})
	frame()
	if down, x := frame(); down || x != 0 {
		t.Fatalf("after the pause: down %v, stick at %v", down, x)
	}
}

func TestGamepadsList(t *testing.T) {
	p := NewPlugin(Config{Vibration: true})
	in := new(core.Input)
	p.bindGamepads(in)
	if p.Gamepads() != nil || p.motor.host == nil {
		t.Fatal("wrong start")
	}
	p.pads.info = func(input.GamepadID) (input.GamepadInfo, bool) {
		return input.GamepadInfo{Name: "Pro", Family: input.GamepadFamilySwitch, Rumble: true}, true
	}
	p.pads.event(input.GamepadEvent{Kind: input.GamepadConnected, ID: 1})
	if got := p.Gamepads(); len(got) != 1 || got[0] != (platform.PadInfo{Pad: 1, Name: "Pro", Family: core.PadSwitch, Vibration: true}) {
		t.Fatal(got)
	}
	p.SetStickDeadZone(.5)
	p.bindGamepads(in) // the window opens again
	if p.Gamepads() != nil || p.pads.deadZone != .5 {
		t.Fatal("a controller of the closed window is left, or the setting is gone")
	}
}
