package gameui

// Device is the kind of hardware an input came from.
type Device uint8

const (
	Keyboard Device = iota
	Gamepad
)

// Control names one physical key or button, such as {Keyboard, "Enter"}
// or {Gamepad, "A"}. Codes are chosen by the host. The router tracks
// press ownership per control, so the same code on another device is a
// different control.
type Control struct {
	Device Device
	Code   string
}

// Button is a set of logical UI meanings shared by keyboard and gamepad.
// One control may carry several, such as Escape meaning Cancel and Pause.
type Button uint8

const (
	Up Button = 1 << iota
	Down
	Left
	Right
	Confirm
	Cancel
	Pause
)

// direction returns the first navigation button in b, or 0.
func (b Button) direction() Button {
	for _, d := range []Button{Up, Down, Left, Right} {
		if b&d != 0 {
			return d
		}
	}
	return 0
}

// Phase is the edge of a control: its press, an auto-repeat while it is
// held, or its release.
type Phase uint8

const (
	Press Phase = iota + 1
	Repeat
	Release
)

// Input is one edge of one control. Buttons is empty for controls the UI
// does not use; the router still tracks who owns them.
type Input struct {
	Control Control
	Buttons Button
	Phase   Phase
}

// Keymap gives the logical buttons of each physical control.
type Keymap map[Control]Button

// DefaultKeymap maps arrow keys, Enter, Space, Escape and Backspace on the
// keyboard, and the d-pad, A, B and Start on a gamepad. Escape both opens
// the pause menu and backs out of one screen.
func DefaultKeymap() Keymap {
	k, g := Keyboard, Gamepad
	return Keymap{
		{k, "ArrowUp"}: Up, {k, "ArrowDown"}: Down, {k, "ArrowLeft"}: Left, {k, "ArrowRight"}: Right,
		{k, "Enter"}: Confirm, {k, "Space"}: Confirm, {k, "Escape"}: Cancel | Pause, {k, "Backspace"}: Cancel,
		{g, "DPadUp"}: Up, {g, "DPadDown"}: Down, {g, "DPadLeft"}: Left, {g, "DPadRight"}: Right,
		{g, "A"}: Confirm, {g, "B"}: Cancel, {g, "Start"}: Pause,
	}
}

// Input builds an edge of c with its mapped buttons.
func (k Keymap) Input(c Control, p Phase) Input {
	return Input{Control: c, Buttons: k[c], Phase: p}
}
