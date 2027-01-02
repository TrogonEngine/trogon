package platform

import "github.com/trogonengine/trogon/foundation/core"

// Gamepad buttons, the codes of [core.DeviceGamepad] events. They are numbered
// as in the W3C Standard Gamepad and by position: PadSouth is the bottom face
// button on every controller, whatever is printed on it. [PadLabel] gives the
// printed name.
const (
	PadSouth      uint16 = 0 // A on Xbox controllers, Cross on PlayStation, B on Switch
	PadEast       uint16 = 1
	PadWest       uint16 = 2
	PadNorth      uint16 = 3
	PadLB         uint16 = 4
	PadRB         uint16 = 5
	PadLT         uint16 = 6 // a trigger pulled past its threshold
	PadRT         uint16 = 7
	PadBack       uint16 = 8
	PadStart      uint16 = 9
	PadLeftStick  uint16 = 10 // the stick pressed in
	PadRightStick uint16 = 11
	PadUp         uint16 = 12
	PadDown       uint16 = 13
	PadLeft       uint16 = 14
	PadRight      uint16 = 15
	PadGuide      uint16 = 16

	// The left stick pushed far in one direction, as buttons outside the W3C
	// range. Menus bind them next to the d-pad. A binding screen must not
	// offer them: they go down whenever the player walks.
	PadStickUp    uint16 = 20
	PadStickDown  uint16 = 21
	PadStickLeft  uint16 = 22
	PadStickRight uint16 = 23
)

// Gamepad axes, the codes of [core.InputAxis] events. Sticks go from -1 to 1,
// right and down positive, and triggers from 0 to 1.
const (
	PadLeftX        = 0
	PadLeftY        = 1
	PadRightX       = 2
	PadRightY       = 3
	PadLeftTrigger  = 4
	PadRightTrigger = 5
)

// PadLabel returns what is printed on a button of a controller of family f. It
// is empty for a code that no controller has. The PlayStation face buttons are
// the symbols themselves.
func PadLabel(f core.PadFamily, code uint16) string {
	if f > core.PadSwitch {
		f = core.PadXbox
	}
	switch code {
	case PadUp:
		return "D-pad ↑"
	case PadDown:
		return "D-pad ↓"
	case PadLeft:
		return "D-pad ←"
	case PadRight:
		return "D-pad →"
	case PadStickUp:
		return "LS ↑"
	case PadStickDown:
		return "LS ↓"
	case PadStickLeft:
		return "LS ←"
	case PadStickRight:
		return "LS →"
	case PadGuide:
		return [...]string{"Xbox", "PS", "Home"}[f]
	}
	if code >= PadUp {
		return ""
	}
	return [...][PadUp]string{
		core.PadXbox:        {"A", "B", "X", "Y", "LB", "RB", "LT", "RT", "View", "Menu", "LS", "RS"},
		core.PadPlayStation: {"×", "○", "□", "△", "L1", "R1", "L2", "R2", "Create", "Options", "L3", "R3"},
		core.PadSwitch:      {"B", "A", "Y", "X", "L", "R", "ZL", "ZR", "−", "+", "LS", "RS"},
	}[f][code]
}

// PadInfo describes a connected controller.
type PadInfo struct {
	Pad       int    // its number in [core.InputEvent], from 1
	Name      string // as the system calls it
	Family    core.PadFamily
	Vibration bool // it has motors
}

// Gamepads is the optional controller side of a [Window], found by type
// assertion. It is for a settings screen. The game itself reads
// [core.InputSnapshot], which a replay gives back.
type Gamepads interface {
	// Gamepads returns the connected controllers, by number. Call it from
	// the update half.
	Gamepads() []PadInfo
	// SetStickDeadZone sets how much of a stick's travel around the centre
	// counts as none, from 0 to 0.9, for a worn stick. Call it from the
	// update half.
	SetStickDeadZone(radius float32)
}
