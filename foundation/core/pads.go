package core

import (
	"fmt"
	"math"
	"math/bits"
)

// MaxPads is how many controllers can be connected at once. They are numbered
// from 1, and an event with Pad 0 is from the first one.
const MaxPads = 8

// PadFamily is whose symbols a controller's buttons carry.
type PadFamily uint8

// The families. A controller of no known family is taken to carry Xbox
// letters, as most do.
const (
	PadXbox PadFamily = iota
	PadPlayStation
	PadSwitch

	padFamilyCount = iota
)

// String returns the family's name.
func (f PadFamily) String() string {
	switch f {
	case PadXbox:
		return "Xbox"
	case PadPlayStation:
		return "PlayStation"
	case PadSwitch:
		return "Switch"
	}
	return fmt.Sprintf("PadFamily(%d)", uint8(f))
}

// DeviceSet is what one local player plays with: the keyboard and mouse,
// controllers, or both.
type DeviceSet uint16

// KeyboardMouse is the keyboard and the mouse, which belong together.
const KeyboardMouse DeviceSet = 1

const allDevices DeviceSet = 1<<(MaxPads+1) - 1

// PadDevice returns the set of controller pad, from 1 to [MaxPads].
func PadDevice(pad int) DeviceSet {
	if pad < 1 || pad > MaxPads {
		return 0
	}
	return 1 << pad
}

// Has reports whether s holds every device of d.
func (s DeviceSet) Has(d DeviceSet) bool { return s&d == d }

// Pad returns the number of the first controller in s, or 0 for none.
func (s DeviceSet) Pad() int {
	if s &^= KeyboardMouse; s&allDevices == 0 {
		return 0
	}
	return bits.TrailingZeros16(uint16(s))
}

// from returns the device that sent ev, or 0 for an event of the window.
func (ev InputEvent) from() DeviceSet {
	switch ev.Kind {
	case InputFocus, InputReset:
		return 0
	}
	if ev.Device == DeviceGamepad {
		return PadDevice(ev.pad() + 1)
	}
	return KeyboardMouse
}

// pad returns the index of the controller that sent ev.
func (ev InputEvent) pad() int { return max(int(ev.Pad), 1) - 1 }

// padState is one controller.
type padState struct {
	connected bool
	family    PadFamily
	down      inputBits
	axes      [GamepadAxes]float32
}

// padStates are all controllers. Together they act as one: a button is down
// while any of them holds it, and a stick is the one pushed furthest.
type padStates [MaxPads]padState

func (p *padStates) holds(code uint16) bool {
	for i := range p {
		if p[i].down.has(code) {
			return true
		}
	}
	return false
}

func (p *padStates) stick(x, y int) (float32, float32) {
	var bx, by float32
	best := float32(0)
	for i := range p {
		ax, ay := p[i].axes[x], p[i].axes[y]
		if l := float32(ax*ax) + float32(ay*ay); l > best {
			bx, by, best = ax, ay, l
		}
	}
	return bx, by
}

// axis returns one axis of the controllers together. The first four are the
// two sticks, whose axes come from the same controller.
func (p *padStates) axis(i int) float32 {
	if i < 4 {
		x, y := p.stick(i&^1, i|1)
		if i&1 == 0 {
			return x
		}
		return y
	}
	v := float32(0)
	for j := range p {
		if a := p[j].axes[i]; math.Abs(float64(a)) > math.Abs(float64(v)) {
			v = a
		}
	}
	return v
}

func (p *padStates) hashTo(h *StateHasher) {
	for i := range p {
		s := &p[i]
		if *s == (padState{}) {
			continue
		}
		h.Int64(int64(i))
		h.Bool(s.connected)
		h.Int64(int64(s.family))
		for _, word := range s.down {
			h.Uint64(word)
		}
		for _, a := range s.axes {
			h.Float32(a)
		}
	}
}

// PadConnected reports whether controller pad, from 1 to [MaxPads], is
// connected, and its family.
func (s *InputSnapshot) PadConnected(pad int) (PadFamily, bool) {
	if pad < 1 || pad > MaxPads {
		return PadXbox, false
	}
	p := &s.pads[pad-1]
	return p.family, p.connected
}

// PadDown reports whether button code of controller pad is down.
// [InputSnapshot.Down] looks at all controllers.
func (s *InputSnapshot) PadDown(pad int, code uint16) bool {
	return pad >= 1 && pad <= MaxPads && code < InputCodes && s.pads[pad-1].down.has(code)
}

// PadAxis returns an axis of controller pad. [InputSnapshot.Axis] looks at all
// controllers.
func (s *InputSnapshot) PadAxis(pad, axis int) float32 {
	if pad < 1 || pad > MaxPads || axis < 0 || axis >= GamepadAxes {
		return 0
	}
	return s.pads[pad-1].axes[axis]
}

// LastUsed returns the device the player used last, so that a game can show
// the right button names: [DeviceGamepad] and the family of the controller,
// [DeviceTouch], or [DeviceKeyboard] for the keyboard and the mouse. A controller that only lies
// there, or a mouse that is only bumped, does not count.
func (s *InputSnapshot) LastUsed() (InputDevice, PadFamily) {
	if s.last == 0 {
		if s.touching {
			return DeviceTouch, PadXbox
		}
		return DeviceKeyboard, PadXbox
	}
	return DeviceGamepad, s.pads[s.last-1].family
}

// PadLost reports whether the controller used last was disconnected since the
// previous tick. A game for one player pauses on it. With several players, ask
// [Players.Lost].
func (s *InputSnapshot) PadLost() bool { return s.lost }

// How far a stick, a trigger or the mouse moves before it counts as used.
const (
	axisUsed  = 0.5
	mouseUsed = 4
)

// used reports whether ev counts as the player using its device.
func (ev InputEvent) used() bool {
	switch ev.Kind {
	case InputPress, InputScroll, InputTouch:
		return true
	case InputAxis:
		return math.Abs(float64(ev.X)) > axisUsed
	case InputMotion:
		return math.Abs(float64(ev.X)) >= mouseUsed || math.Abs(float64(ev.Y)) >= mouseUsed
	}
	return false
}

// note follows the device used last.
func (s *InputSnapshot) note(ev InputEvent) {
	if ev.used() {
		s.last, s.touching = uint8(ev.from().Pad()), ev.Device == DeviceTouch
	}
}

func (s *InputSnapshot) disconnect(ev InputEvent) {
	i := ev.pad()
	held := s.pads[i].down
	s.pads[i] = padState{}
	for w, word := range held {
		for ; word != 0; word &= word - 1 {
			s.releasePad(uint16(w*64 + bits.TrailingZeros64(word)))
		}
	}
	if int(s.last) == i+1 {
		s.last, s.lost = 0, true
	}
}

// releasePad follows a controller that let go of a button.
func (s *InputSnapshot) releasePad(code uint16) {
	if s.down[DeviceGamepad].has(code) && !s.pads.holds(code) {
		s.down[DeviceGamepad].clear(code)
		s.released[DeviceGamepad].set(code)
	}
}
