// Package gamepad reads gamepads and feeds them into the App's input
// queue. On Linux it reads evdev devices without cgo: it
// classifies every input device from the capability bits sysfs publishes,
// opens only the ones that are pads, and follows hot-plug through inotify.
// It never opens a keyboard or a mouse. On other systems it finds none.
//
// Buttons and stick axes are numbered as in the W3C Standard Gamepad, and
// by position: button 0 is the bottom face button on every pad, whatever is
// printed on it. [Label] gives the printed name.
package gamepad

// Button codes of [core.DeviceGamepad] events.
const (
	ButtonSouth      = 0 // A on Xbox pads, Cross on PlayStation, B on Switch
	ButtonEast       = 1
	ButtonWest       = 2
	ButtonNorth      = 3
	ButtonLB         = 4
	ButtonRB         = 5
	ButtonLT         = 6 // a trigger past its threshold
	ButtonRT         = 7
	ButtonBack       = 8
	ButtonStart      = 9
	ButtonLeftStick  = 10 // the stick pressed in
	ButtonRightStick = 11
	ButtonDPadUp     = 12
	ButtonDPadDown   = 13
	ButtonDPadLeft   = 14
	ButtonDPadRight  = 15
	ButtonGuide      = 16
	standardButtons  = 17

	// The left stick pushed far in one direction, as buttons outside the
	// W3C range. Menus bind them next to the d-pad. A binding screen must
	// not offer them: they go down whenever the player walks.
	ButtonStickUp    = 20
	ButtonStickDown  = 21
	ButtonStickLeft  = 22
	ButtonStickRight = 23
)

// Axis codes of [core.InputAxis] events. Right and down are positive.
const (
	AxisLeftX  = 0
	AxisLeftY  = 1
	AxisRightX = 2
	AxisRightY = 3
)

// Family is whose symbols a pad's buttons carry.
type Family uint8

// The families. A pad of no known family is taken to carry Xbox letters,
// as most do.
const (
	Xbox Family = iota
	PlayStation
	Switch
)

// String returns the family's name.
func (f Family) String() string {
	switch f {
	case PlayStation:
		return "PlayStation"
	case Switch:
		return "Switch"
	}
	return "Xbox"
}

// Label returns what is printed on a pad of family f at a button, or at a
// stick axis when button is false. It is empty for a code no pad has. The
// PlayStation face buttons are the symbols themselves.
func Label(f Family, code uint16, button bool) string {
	if f > Switch {
		f = Xbox
	}
	if !button {
		switch code {
		case AxisLeftX, AxisLeftY:
			return "LS"
		case AxisRightX, AxisRightY:
			return "RS"
		}
		return ""
	}
	switch code {
	case ButtonDPadUp:
		return "D-pad ↑"
	case ButtonDPadDown:
		return "D-pad ↓"
	case ButtonDPadLeft:
		return "D-pad ←"
	case ButtonDPadRight:
		return "D-pad →"
	case ButtonStickUp:
		return "LS ↑"
	case ButtonStickDown:
		return "LS ↓"
	case ButtonStickLeft:
		return "LS ←"
	case ButtonStickRight:
		return "LS →"
	case ButtonGuide:
		return [...]string{"Xbox", "PS", "Home"}[f]
	}
	if code >= ButtonDPadUp {
		return ""
	}
	return [...][ButtonDPadUp]string{
		Xbox:        {"A", "B", "X", "Y", "LB", "RB", "LT", "RT", "View", "Menu", "LS", "RS"},
		PlayStation: {"×", "○", "□", "△", "L1", "R1", "L2", "R2", "Create", "Options", "L3", "R3"},
		Switch:      {"B", "A", "Y", "X", "L", "R", "ZL", "ZR", "−", "+", "LS", "RS"},
	}[f][code]
}
