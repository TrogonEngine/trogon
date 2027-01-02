package window

import (
	"time"

	"github.com/trogonengine/platform/input"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// The platform reads the controllers and gives them the numbers of the W3C
// Standard Gamepad, which are those of [platform.PadSouth] and the others.
// This file decides what of that reaches the game.

const (
	// triggerDeadZone hides a trigger that does not come back all the way.
	triggerDeadZone = 0.05
	// The left stick counts as a direction button from stickPress until it
	// comes back to stickRelease, so that it does not flutter.
	stickPress   = 0.50
	stickRelease = 0.35
)

// pads turns the platform's events into those of [core.Input].
//
// A control that is down when its controller connects, or when the window gets
// the focus back, gives nothing until it has been let go (§15.14). Without the
// focus nothing is down.
//
// The queue refuses events when it is full, after a long pause. What the game
// has been told changes only with an event that was taken, so the next flush
// sends the rest again.
type pads struct {
	push     func(core.InputEvent, time.Time) bool
	info     func(input.GamepadID) (input.GamepadInfo, bool)
	deadZone float32
	blurred  bool
	slots    [core.MaxPads]pad
}

// pad is a controller, or the last one that had this number.
type pad struct {
	id   input.GamepadID // 0 while it is disconnected
	info input.GamepadInfo
	here bool // the game knows of it
	gone bool // the game does not know yet that the one before has left

	buttons uint32 // as they are, and as they were reported
	out     uint32
	stick   uint32 // the direction button of the left stick
	axes    [input.GamepadAxisCount]float32
	axesOut [input.GamepadAxisCount]float32
	axesAt  time.Time

	waitButtons uint32 // to be ignored until they are released
	waitSticks  [2]bool
	waitTrigger [2]bool
}

func (f *pads) event(e input.GamepadEvent) {
	if e.Kind == input.GamepadConnected {
		f.connect(e)
		return
	}
	i, p := f.find(e.ID)
	if p == nil {
		return
	}
	switch e.Kind {
	case input.GamepadDisconnected:
		f.disconnect(i, e.Time)
	case input.GamepadButtonDown:
		p.buttons |= 1 << e.Button
		f.report(i, e.Time)
	case input.GamepadButtonUp:
		p.buttons &^= 1 << e.Button
		p.waitButtons &^= 1 << e.Button
		f.report(i, e.Time)
	case input.GamepadAxisMotion:
		// A stick is two events, so this waits for flush.
		if e.Axis < input.GamepadAxisCount {
			p.axes[e.Axis] = e.Value
			if p.axesAt.IsZero() {
				p.axesAt = e.Time
			}
		}
	}
}

// screenPad is the ID of the controller on the touch screen. The platform
// counts its own from 1.
const screenPad = ^input.GamepadID(0)

// show gives the state of the controller on the touch screen to the game. It
// connects when it is first used, so that a real one has the first number.
func (f *pads) show(t platform.TouchPad) {
	if t == nil {
		return
	}
	buttons, axes := t.State()
	_, p := f.find(screenPad)
	if p == nil {
		if buttons == 0 && axes == [4]float32{} {
			return
		}
		f.connect(input.GamepadEvent{ID: screenPad, Time: time.Now()})
		if _, p = f.find(screenPad); p == nil {
			return
		}
		// Unlike a button held on a controller that is plugged in, this one
		// was pressed just now.
		p.waitButtons, p.waitSticks, p.waitTrigger = 0, [2]bool{}, [2]bool{}
	}
	p.buttons = buttons
	copy(p.axes[:], axes[:])
}

func (f *pads) find(id input.GamepadID) (int, *pad) {
	for i := range f.slots {
		if f.slots[i].id == id && id != 0 {
			return i, &f.slots[i]
		}
	}
	return -1, nil
}

// connect gives a controller a number: the one it had, if the same model comes
// back, or else the first that no other controller had.
func (f *pads) connect(e input.GamepadEvent) {
	if _, p := f.find(e.ID); p != nil {
		return
	}
	info, known := f.info(e.ID)
	if !known && e.ID == screenPad {
		info = input.GamepadInfo{Name: "Touch screen", GUID: "touch"}
	}
	best, rank := -1, 0
	for i := range f.slots {
		p, r := &f.slots[i], 0
		switch {
		case p.id != 0:
			continue
		case p.info.GUID != "" && p.info.GUID == info.GUID && p.info.Name == info.Name:
			r = 3
		case p.info == (input.GamepadInfo{}):
			r = 2
		default:
			r = 1
		}
		if r > rank {
			best, rank = i, r
		}
	}
	if best < 0 {
		return
	}
	f.slots[best] = pad{id: e.ID, info: info, gone: f.slots[best].gone}
	f.slots[best].hold()
	f.greet(best, e.Time)
}

// greet tells the game that controller i has left or come, if it does not know.
// It reports false while the queue is full.
func (f *pads) greet(i int, at time.Time) bool {
	p := &f.slots[i]
	if p.gone {
		p.gone = !f.send(i, core.InputEvent{Kind: core.InputDisconnect}, at)
	}
	if !p.gone && !p.here && p.id != 0 {
		p.here = f.send(i, core.InputEvent{Kind: core.InputConnect, X: float32(family(p.info.Family))}, at)
	}
	return !p.gone && p.here
}

func (f *pads) disconnect(i int, at time.Time) {
	p := &f.slots[i]
	p.buttons, p.axes = 0, [input.GamepadAxisCount]float32{}
	f.refresh(i, at)
	f.slots[i] = pad{info: p.info, gone: p.gone || p.here}
	f.greet(i, at)
}

// close disconnects all, before the window opens again.
func (f *pads) close() {
	for i := range f.slots {
		if f.slots[i].id != 0 {
			f.disconnect(i, time.Now())
		}
	}
}

func (f *pads) setFocus(on bool) {
	if on != f.blurred {
		return
	}
	f.blurred = !on
	for i := range f.slots {
		if p := &f.slots[i]; p.id != 0 {
			if on {
				p.hold()
			}
			f.refresh(i, time.Now())
		}
	}
}

// flush ends the events of a frame: it reports the sticks and the triggers, and
// what the queue refused before.
func (f *pads) flush() {
	for i := range f.slots {
		if f.slots[i].id != 0 {
			f.refresh(i, f.slots[i].axesAt)
			f.slots[i].axesAt = time.Time{}
		} else {
			f.greet(i, time.Time{})
		}
	}
}

// hold makes all that is down wait until it is let go. The events of the frame
// say what that is, and the rest stops waiting with the next refresh.
func (p *pad) hold() {
	p.waitButtons = 1<<input.GamepadButtonCount - 1
	p.waitSticks, p.waitTrigger = [2]bool{true, true}, [2]bool{true, true}
}

// refresh reports all that changed of controller i.
func (f *pads) refresh(i int, at time.Time) {
	p := &f.slots[i]
	p.waitButtons &= p.buttons
	axes := f.calm(p)
	if f.blurred {
		axes = [input.GamepadAxisCount]float32{}
	}
	p.stick = p.direction(axes[input.GamepadAxisLeftX], axes[input.GamepadAxisLeftY])
	f.report(i, at)
	if !p.here {
		return
	}
	for a, v := range axes {
		if v != p.axesOut[a] && f.send(i, core.InputEvent{Kind: core.InputAxis, Code: uint16(a), X: v}, at) {
			p.axesOut[a] = v
		}
	}
}

// report reports the buttons that changed of controller i.
func (f *pads) report(i int, at time.Time) {
	p := &f.slots[i]
	if !f.greet(i, at) {
		return
	}
	buttons := p.stick
	if !f.blurred {
		buttons |= p.buttons &^ p.waitButtons
	}
	changed := buttons ^ p.out
	for code := uint16(0); code < 32; code++ {
		if changed&(1<<code) == 0 {
			continue
		}
		kind := core.InputRelease
		if buttons&(1<<code) != 0 {
			kind = core.InputPress
		}
		if f.send(i, core.InputEvent{Kind: kind, Code: code}, at) {
			p.out ^= 1 << code
		}
	}
}

// calm returns the axes with the dead zones, and 0 for those that wait.
func (f *pads) calm(p *pad) (out [input.GamepadAxisCount]float32) {
	for s := range p.waitSticks {
		x, y := input.StickDeadzone(p.axes[2*s], p.axes[2*s+1], f.deadZone)
		p.waitSticks[s] = p.waitSticks[s] && (x != 0 || y != 0)
		if !p.waitSticks[s] {
			out[2*s], out[2*s+1] = x, y
		}
	}
	for t := range p.waitTrigger {
		a := input.GamepadAxisLeftTrigger + input.GamepadAxis(t)
		v := input.AxisDeadzone(p.axes[a], triggerDeadZone)
		p.waitTrigger[t] = p.waitTrigger[t] && v != 0
		if !p.waitTrigger[t] {
			out[a] = v
		}
	}
	return out
}

// direction returns the direction button of the left stick: none, or the one
// of its longer axis. The one that is down stays until the stick comes back on
// that axis, so a diagonal does not flutter between two.
func (p *pad) direction(x, y float32) uint32 {
	best, at := float32(0), -1
	for i, v := range [4]float32{-y, y, -x, x} { // up, down, left, right
		bit := uint32(1) << (int(platform.PadStickUp) + i)
		if p.stick == bit && v > stickRelease {
			return bit
		}
		if v > best {
			best, at = v, i
		}
	}
	if best < stickPress {
		return 0
	}
	return 1 << (int(platform.PadStickUp) + at)
}

// send reports whether the queue took the event.
func (f *pads) send(i int, ev core.InputEvent, at time.Time) bool {
	ev.Device, ev.Pad = core.DeviceGamepad, uint8(i+1)
	return f.push(ev, at)
}

func family(f input.GamepadFamily) core.PadFamily {
	switch f {
	case input.GamepadFamilyPlayStation:
		return core.PadPlayStation
	case input.GamepadFamilySwitch:
		return core.PadSwitch
	}
	return core.PadXbox
}

// bindGamepads sends the controllers to the game and to the motors.
func (p *Plugin) bindGamepads(in *core.Input) {
	p.pads.close() // of a window that opened before, see Drive
	p.pads = pads{
		push: in.PushAt,
		info: p.gp.Gamepads().Info, deadZone: p.pads.deadZone,
	}
	p.motor = motor{}
	if p.cfg.Vibration {
		p.motor.host = p.gp
	}
	if !p.gc.Gamepads {
		return
	}
	p.gp.OnGamepad(func(e input.GamepadEvent) {
		if p.cfg.Vibration {
			p.motor.event(e)
		}
		if !p.cfg.NoGamepads {
			p.pads.event(e)
		}
	})
}

// Gamepads implements [platform.Gamepads].
func (p *Plugin) Gamepads() []platform.PadInfo {
	var out []platform.PadInfo
	for i := range p.pads.slots {
		if s := &p.pads.slots[i]; s.id != 0 {
			out = append(out, platform.PadInfo{Pad: i + 1, Name: s.info.Name, Family: family(s.info.Family), Vibration: s.info.Rumble})
		}
	}
	return out
}

// SetStickDeadZone implements [platform.Gamepads].
func (p *Plugin) SetStickDeadZone(radius float32) {
	if radius != radius {
		radius = input.DefaultGamepadDeadzone
	}
	p.pads.deadZone = radius
}
