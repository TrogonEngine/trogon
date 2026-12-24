package gamepad

import (
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/core"
)

// Thresholds. The stick dead zone is the only one a player can set.
const (
	// DefaultDeadzone is the radius of the stick's dead zone. A stick at
	// 0.12 of its travel gives 0 and one at 0.20 gives 0.09 (§13 M6.5).
	DefaultDeadzone = 0.12
	maxDeadzone     = 0.9

	// A trigger is down from triggerPress until it comes back to
	// triggerRelease, so that a finger resting near the threshold does not
	// make it flutter. The stick as a d-pad works the same way.
	triggerPress   = 0.30
	triggerRelease = 0.20
	navPress       = 0.50
	navRelease     = 0.35
)

// Deadzone applies a radial dead zone: inside it the stick is centred, and
// outside it the travel that is left covers 0 to 1 again, in the direction
// the stick points. The result is never longer than 1, diagonals included.
func Deadzone(x, y, radius float32) (float32, float32) {
	r := min(max(float64(radius), 0), maxDeadzone)
	length := math.Hypot(float64(x), float64(y))
	if !(length > r) || math.IsInf(length, 0) {
		return 0, 0
	}
	// Float32 rounding may leave a length a hair above 1; scale it back.
	scale := (min(length, 1) - r) / (1 - r) / length
	fx, fy := float32(float64(x)*scale), float32(float64(y)*scale)
	if l := math.Hypot(float64(fx), float64(fy)); l > 1 {
		fx, fy = math.Nextafter32(fx, 0), math.Nextafter32(fy, 0)
	}
	return fx, fy
}

// AxisRange is an absolute axis's range and present value.
type AxisRange struct{ Value, Min, Max int32 }

// unit maps v to -1 to 1. An axis with no range stays centred.
func (r AxisRange) unit(v int32) float64 {
	if r.Max <= r.Min {
		return 0
	}
	span := float64(r.Max) - float64(r.Min)
	return min(max(2*(float64(v)-float64(r.Min))/span-1, -1), 1)
}

// EventKind is what a source [Event] reports.
type EventKind uint8

// The kinds of event.
const (
	// Connected is a pad that can be read now: Device and Axes are set.
	Connected EventKind = iota + 1
	// Changed is one kernel event of a pad: Type, Code and Value.
	Changed
	// Resynced is a pad whose events were lost. Its buttons count as
	// released until they are pressed again. Axes holds the axes, which
	// count as at rest without it.
	Resynced
	// Hidden is a pad that is still there but no longer read, because
	// Steam Input now shows a virtual one for it.
	Hidden
	// Resumed is a pad that was not read for a while, as in a hidden tab.
	// Axes holds the axes. Whatever is held gives nothing until let go.
	Resumed
	// Disconnected is a pad that is gone.
	Disconnected
)

// Event is what a [Source] reports about one pad.
type Event struct {
	Kind   EventKind
	Pad    string // Device.ID
	Device *Device
	Axes   map[uint16]AxisRange

	Type, Code uint16
	Value      int32
	At         time.Time
}

// pad is a connected pad's state.
type pad struct {
	id       string
	family   Family
	bindings []binding
	values   []float32 // per binding, as last reported
	axes     map[uint16]AxisRange
	triggers [2]bool
}

func newPad(e Event, db *Mappings) *pad {
	m := db.Find(e.Device)
	p := &pad{id: e.Pad, family: e.Device.family(), bindings: bind(e.Device, m), axes: e.Axes}
	if m != nil && m.typed {
		p.family = m.Family
	}
	p.values = make([]float32, len(p.bindings))
	p.reset(e.Axes)
	return p
}

// reset releases the buttons and puts the axes where axes says, or at rest
// if it does not say.
func (p *pad) reset(axes map[uint16]AxisRange) {
	for i, b := range p.bindings {
		p.values[i] = 0
		if r, ok := axes[b.code]; ok && b.typ == evAbs {
			p.values[i] = p.value(b, r.Value)
		}
	}
	p.triggers = [2]bool{}
}

func (p *pad) change(typ, code uint16, value int32) {
	for i, b := range p.bindings {
		if b.typ == typ && b.code == code {
			p.values[i] = p.value(b, value)
		}
	}
}

// value converts a kernel value for b: 0 to 1 for a button, a trigger or
// half a stick axis, -1 to 1 for a whole one.
func (p *pad) value(b binding, raw int32) float32 {
	if b.typ == evKey {
		if raw != 0 {
			return 1
		}
		return 0
	}
	v := p.axes[b.code].unit(raw)
	if b.invert {
		v = -v
	}
	switch {
	case b.half != 0:
		v = max(v*float64(b.half), 0)
	case b.out.kind != outAxis || b.out.sign != 0:
		if r := p.axes[b.code]; r.Max <= r.Min {
			return 0
		}
		v = (v + 1) / 2
	}
	return float32(v)
}

// controlState is the standard pad's state.
type controlState struct {
	buttons uint32
	sticks  [2][2]float32
}

// state evaluates the pad, with the dead zone and the trigger thresholds
// applied.
func (p *pad) state(deadzone float32) controlState {
	var s controlState
	var triggers [2]float32
	for i, b := range p.bindings {
		v := p.values[i]
		switch b.out.kind {
		case outButton:
			if v > .5 {
				s.buttons |= 1 << b.out.code
			}
		case outAxis:
			if b.out.sign < 0 {
				v = -v
			}
			a := &s.sticks[b.out.code/2][b.out.code%2]
			*a = min(max(*a+v, -1), 1)
		case outTrigger:
			triggers[b.out.code] = max(triggers[b.out.code], v)
		}
	}
	for i, v := range triggers {
		p.triggers[i] = v >= triggerPress || p.triggers[i] && v > triggerRelease
		if p.triggers[i] {
			s.buttons |= 1 << (ButtonLT + i)
		}
	}
	for i, v := range s.sticks {
		s.sticks[i][0], s.sticks[i][1] = Deadzone(v[0], v[1], deadzone)
	}
	return s
}

// feeder turns the pads' events into the one gamepad core knows. Buttons of
// several pads are OR-ed, and each stick is the one pushed furthest.
//
// A control that is down when its pad connects or when the window gets the
// focus back gives nothing until it has been let go, and a stick until both
// its axes have been centred (§15.14).
type feeder struct {
	db       *Mappings
	deadzone float32
	push     func(core.InputEvent, time.Time)

	pads      []*pad // in the order they connected
	last      *pad   // the pad last used, or the first to connect
	unfocused bool

	waitButtons uint32 // down, and to be ignored until released
	waitStick   [2]bool

	out     uint32 // buttons reported down, ButtonStickUp and on included
	axes    [4]float32
	axesOut [4]float32
	axesAt  time.Time
}

func (f *feeder) pad(id string) (int, *pad) {
	for i, p := range f.pads {
		if p.id == id {
			return i, p
		}
	}
	return -1, nil
}

// physical is the state of all pads together.
func (f *feeder) physical() controlState {
	var all controlState
	for _, p := range f.pads {
		s := p.state(f.deadzone)
		all.buttons |= s.buttons
		for i, v := range s.sticks {
			if b := all.sticks[i]; v[0]*v[0]+v[1]*v[1] > b[0]*b[0]+b[1]*b[1] {
				all.sticks[i] = v
			}
		}
	}
	return all
}

// hold makes everything in s wait for neutral.
func (f *feeder) hold(s controlState) {
	f.waitButtons |= s.buttons
	for i, v := range s.sticks {
		f.waitStick[i] = f.waitStick[i] || v != [2]float32{}
	}
}

func (f *feeder) setFocused(focused bool) {
	if focused != f.unfocused {
		return
	}
	f.unfocused = !focused
	if focused {
		f.hold(f.physical())
	}
	f.refresh(time.Time{})
}

// handle applies one event and reports whether it was the pad last used
// going away.
func (f *feeder) handle(e Event) (disconnected bool) {
	i, p := f.pad(e.Pad)
	switch {
	case e.Kind == Connected && p == nil && e.Device != nil:
		p = newPad(e, f.db)
		if len(f.pads) == 0 {
			f.last = p
		}
		f.pads = append(f.pads, p)
		f.hold(p.state(f.deadzone))
	case p == nil:
		return false
	case e.Kind == Changed:
		before := f.out
		axes := f.axes
		p.change(e.Type, e.Code, e.Value)
		f.refresh(e.At)
		if f.out&^before != 0 || f.axes != axes && f.axes != [4]float32{} {
			f.last = p
		}
		return false
	case e.Kind == Resynced:
		if e.Axes != nil {
			p.axes = e.Axes
		}
		p.reset(e.Axes)
	case e.Kind == Resumed:
		p.reset(e.Axes)
		f.hold(p.state(f.deadzone))
	case e.Kind == Hidden, e.Kind == Disconnected:
		f.pads = slices.Delete(f.pads, i, i+1)
		used := p == f.last
		if used && len(f.pads) > 0 {
			f.last = f.pads[0]
		}
		f.refresh(e.At)
		return used && e.Kind == Disconnected
	}
	f.refresh(e.At)
	return false
}

// refresh reports the buttons that changed. Axes wait for flush: a stick
// sends far more positions than a tick can use.
func (f *feeder) refresh(at time.Time) {
	s := f.physical()
	f.waitButtons &= s.buttons
	s.buttons &^= f.waitButtons
	for i, v := range s.sticks {
		if v == [2]float32{} {
			f.waitStick[i] = false
		} else if f.waitStick[i] {
			s.sticks[i] = [2]float32{}
		}
	}
	if f.unfocused {
		s = controlState{}
	}
	s.buttons |= f.navigate(s.sticks[0])
	axes := [4]float32{s.sticks[0][0], s.sticks[0][1], s.sticks[1][0], s.sticks[1][1]}
	if f.axes != axes {
		if f.axesAt.IsZero() {
			f.axesAt = at
		}
		f.axes = axes
	}
	changed := f.out ^ s.buttons
	f.out = s.buttons
	for code := uint16(0); code < 32; code++ {
		if changed&(1<<code) == 0 {
			continue
		}
		kind := core.InputRelease
		if s.buttons&(1<<code) != 0 {
			kind = core.InputPress
		}
		f.push(core.InputEvent{Kind: kind, Device: core.DeviceGamepad, Code: code}, at)
	}
}

// navigate returns the direction button of the left stick: none, or the one
// of its longer axis. The direction that is down stays until the stick
// comes back on that axis, so a diagonal does not flutter between two.
func (f *feeder) navigate(stick [2]float32) uint32 {
	travel := [4]float32{-stick[1], stick[1], -stick[0], stick[0]} // up, down, left, right
	best, at := float32(0), -1
	for i, v := range travel {
		if f.out&(1<<(ButtonStickUp+i)) != 0 && v > navRelease {
			return 1 << (ButtonStickUp + i)
		}
		if v > best {
			best, at = v, i
		}
	}
	if best < navPress {
		return 0
	}
	return 1 << (ButtonStickUp + at)
}

// flush reports the axes that changed since the last flush.
func (f *feeder) flush() {
	for i, v := range f.axes {
		if v != f.axesOut[i] {
			f.push(core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: uint16(i), X: v}, f.axesAt)
		}
	}
	f.axesOut, f.axesAt = f.axes, time.Time{}
}
