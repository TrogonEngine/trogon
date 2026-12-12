// Package platform is the contract of the platform plugins (Tier 1): the
// window, the physical key codes of keyboard input ([Key]) and mouse
// buttons, and later gamepad and OS integration (§11). Input itself flows
// through [core.Input]: a window plugin pushes events, and systems read
// the per-tick [core.InputSnapshot].
//
// plugins/window implements [Window] on gogpu and provides [CapWindow].
// Gameplay, the editor and tools reach the window through this interface,
// never through the window library.
package platform

import "github.com/trogonengine/trogon/core"

// CapWindow is provided by a window plugin. The provider stores a [Window]
// resource in Init.
const CapWindow core.Capability = "platform.window"

// Window is the application's main window. Call its methods from the
// update half (systems in PreUpdate to PostUpdate), which runs on the
// thread that owns the window. Calls that change the window are requests;
// their effect shows in a later frame.
type Window interface {
	// Size returns the client area in logical units (points on macOS,
	// pixels divided by the scale factor elsewhere).
	Size() (width, height int)
	// FramebufferSize returns the client area in physical pixels: the
	// size of the swapchain image. It is 0 by 0 while the window is
	// minimized on platforms that report it.
	FramebufferSize() (width, height int)
	// ScaleFactor returns physical pixels per logical unit (the DPI scale).
	ScaleFactor() float64
	// Focused reports whether the window has input focus.
	Focused() bool

	// RequestSize asks for a client area of width by height logical units.
	RequestSize(width, height int)
	// Minimize asks the window manager to minimize the window. Some
	// platforms ignore it (see the window plugin).
	Minimize()
	// Restore restores a minimized window. It reports false where the
	// window plugin cannot do it.
	Restore() bool
	// ToggleMaximize maximizes the window, or restores it if it is
	// maximized.
	ToggleMaximize()
	// SetTitle sets the window title.
	SetTitle(title string)
	// Close asks the window to close; the run then ends.
	Close()
	// SetPointerLocked hides the pointer and keeps it in the window, and
	// reports mouse movement as relative motion (InputMotion) that the
	// window's edges do not stop, for mouse look (§15.14). Off restores
	// the pointer. Where the platform cannot lock, it does nothing.
	SetPointerLocked(on bool)
}
