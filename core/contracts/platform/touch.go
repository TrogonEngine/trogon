package platform

// TouchPad is a controller on a touch screen, which a window asks about each
// finger. Places and sizes are in logical pixels.
type TouchPad interface {
	// Down reports whether a finger that came down at x, y in a window of w
	// by h is on a control. The pad then has the finger until Up.
	Down(finger int, x, y, w, h float32) bool
	// Move tells where a finger went, and Up that it was lifted. They report
	// whether the pad has, or had, that finger.
	Move(finger int, x, y float32) bool
	Up(finger int) bool
	// State returns the buttons that are down, one bit per code, and the axes
	// of the two sticks. The window calls it once a frame.
	State() (buttons uint32, axes [4]float32)
	// Release lets go of all, as when the window loses the focus.
	Release()
}
