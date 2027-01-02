package window

import (
	"errors"
	"slices"
	"testing"
	"time"

	gogpu "github.com/trogonengine/platform"
	"github.com/trogonengine/platform/input"

	"github.com/trogonengine/trogon/foundation/core"
)

type rumble struct {
	id        input.GamepadID
	low, high float32
	d         time.Duration
}

type fakePads struct {
	calls []rumble
	err   error
}

func (f *fakePads) SetGamepadRumble(id input.GamepadID, low, high float32, d time.Duration) error {
	f.calls = append(f.calls, rumble{id, low, high, d})
	return f.err
}

func TestVibrationFollowsTheController(t *testing.T) {
	f := &fakePads{}
	m := motor{host: f}
	want := func(step string, calls ...rumble) {
		t.Helper()
		if !slices.Equal(f.calls, calls) {
			t.Fatalf("%s: %v, want %v", step, f.calls, calls)
		}
		f.calls = nil
	}
	vibrate := func() {
		t.Helper()
		if err := m.vibrate(.5, .25, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	vibrate()
	want("no controller")

	m.event(input.GamepadEvent{Kind: input.GamepadConnected, ID: 1})
	m.event(input.GamepadEvent{Kind: input.GamepadConnected, ID: 2})
	vibrate()
	want("the first one", rumble{1, .5, .25, time.Second})

	m.event(input.GamepadEvent{Kind: input.GamepadAxisMotion, ID: 2, Value: .1})
	vibrate()
	want("the other one drifts", rumble{1, .5, .25, time.Second})

	m.event(input.GamepadEvent{Kind: input.GamepadAxisMotion, ID: 2, Value: -.9})
	vibrate()
	want("the player takes the other one", rumble{1, 0, 0, 0}, rumble{2, .5, .25, time.Second})

	m.event(input.GamepadEvent{Kind: input.GamepadDisconnected, ID: 2})
	vibrate()
	want("it was unplugged", rumble{1, .5, .25, time.Second})

	if err := errors.Join(m.vibrate(0, 0, time.Second), m.vibrate(0, 0, time.Second)); err != nil {
		t.Fatal(err)
	}
	want("stop once", rumble{1, 0, 0, 0})
}

func TestVibrationErrors(t *testing.T) {
	f := &fakePads{}
	m := motor{host: f}
	m.event(input.GamepadEvent{Kind: input.GamepadConnected, ID: 1})
	for _, err := range []error{gogpu.ErrGamepadNoRumble, gogpu.ErrGamepadNotConnected, gogpu.ErrGamepadsDisabled} {
		f.err = err
		if got := m.vibrate(1, 1, time.Second); got != nil {
			t.Errorf("%v was reported", got)
		}
	}
	f.err = errors.New("broken")
	if err := m.vibrate(1, 1, time.Second); !errors.Is(err, f.err) {
		t.Errorf("got %v", err)
	}
	if m.running != 0 {
		t.Error("counts as running after a failure")
	}
}

// Without the setting nothing vibrates, and a game that reads the controllers
// itself can still use the motors.
func TestVibrationIsOptIn(t *testing.T) {
	if NewPlugin(Config{NoGamepads: true}).gc.Gamepads || !NewPlugin(Config{NoGamepads: true, Vibration: true}).gc.Gamepads || !NewPlugin(Config{}).gc.Gamepads {
		t.Fatal("the settings do not decide whether controllers are read")
	}
	p := NewPlugin(Config{})
	p.bindGamepads(new(core.Input))
	if p.motor.host != nil {
		t.Fatal("the motors are on")
	}
	p.Vibrate(1, 1, time.Second)
}
