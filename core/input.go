package core

import (
	"fmt"
	"math"
	"math/bits"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
)

// InputDevice is the kind of device an input event comes from.
type InputDevice uint8

// The input devices. Codes are per device: a key on the keyboard, a button
// on the mouse or a gamepad, an axis on a gamepad.
const (
	// DeviceKeyboard codes are physical key positions, USB HID usage IDs
	// from the keyboard page (0x07): 0x04 is the key labeled A on a US
	// layout, wherever the user's layout puts its A. contracts/platform
	// names them. Bindings use these codes; the label shown to the user
	// comes from the layout.
	DeviceKeyboard InputDevice = iota
	// DeviceMouse codes are buttons, 0 for the primary (left) button.
	DeviceMouse
	// DeviceGamepad codes are buttons, and for [InputAxis] events, axes.
	DeviceGamepad
	// DeviceTouch codes are fingers on a touch screen, from 0 to
	// [MaxTouches]-1. See [InputSnapshot.Touches].
	DeviceTouch

	inputDeviceCount = iota
)

// String returns the device's name, such as "keyboard".
func (d InputDevice) String() string {
	switch d {
	case DeviceKeyboard:
		return "keyboard"
	case DeviceMouse:
		return "mouse"
	case DeviceGamepad:
		return "gamepad"
	case DeviceTouch:
		return "touch"
	}
	return fmt.Sprintf("InputDevice(%d)", uint8(d))
}

// Limits of the input snapshot.
const (
	// InputCodes is the number of button codes per device: codes run from
	// 0 to InputCodes-1. An event with a larger code is dropped.
	InputCodes = 256
	// GamepadAxes is the number of gamepad axes: codes of [InputAxis]
	// events run from 0 to GamepadAxes-1.
	GamepadAxes = 8
	// MaxQueuedInput is the most events [Input] holds between two ticks.
	// Pointer, motion, scroll and axis events coalesce (see [Input.Push]),
	// so only a burst of button events, or a long hold of the simulation,
	// reaches it.
	MaxQueuedInput = 1 << 14
)

// InputSource tags who produced an event: live devices, a replay, or an
// agent (blueprint §15.14). [Input.SetAccepted] chooses the sources the
// simulation sees, so that a replay or an agent can mask the hardware.
type InputSource uint8

// The input sources.
const (
	SourceHardware InputSource = iota // a device the user holds
	SourceReplay                      // a recorded stream played back
	SourceAgent                       // an agent's sim.inject_input, or a test

	inputSourceCount = iota
)

// String returns the source's name, such as "replay".
func (s InputSource) String() string {
	switch s {
	case SourceHardware:
		return "hardware"
	case SourceReplay:
		return "replay"
	case SourceAgent:
		return "agent"
	}
	return fmt.Sprintf("InputSource(%d)", uint8(s))
}

// SourceMask is a set of [InputSource] values.
type SourceMask uint8

// AllSources accepts every source. It is what a new [Input] accepts.
const AllSources SourceMask = 1<<inputSourceCount - 1

// Sources returns the mask holding srcs.
func Sources(srcs ...InputSource) SourceMask {
	var m SourceMask
	for _, s := range srcs {
		m |= 1 << s
	}
	return m
}

// Has reports whether m holds s.
func (m SourceMask) Has(s InputSource) bool { return m&(1<<s) != 0 }

// InputKind is what an [InputEvent] reports.
type InputKind uint8

// The kinds of input event.
const (
	// InputPress is a button going down: Device and Code. A press of a
	// button that is already down (key repeat) changes nothing.
	InputPress InputKind = iota + 1
	// InputRelease is a button going up: Device and Code.
	InputRelease
	// InputAxis sets gamepad axis Code to X, in [-1, 1].
	InputAxis
	// InputPointer is the pointer's position in the window, in physical
	// pixels: X and Y.
	InputPointer
	// InputMotion is relative pointer motion, X and Y, in device units.
	// It is raw where the platform has raw motion, so it carries no
	// pointer acceleration; motion events between two ticks are summed.
	InputMotion
	// InputScroll is wheel or touchpad scrolling, X and Y, in lines: one
	// for a notch of a wheel, and a part of one for a touchpad's event.
	// Scroll events between two ticks are summed.
	InputScroll
	// InputFocus is the window gaining (X = 1) or losing (X = 0) focus.
	// Losing it releases every button that is down, zeroes the axes and
	// forgets the motion of the tick so far
	// (blueprint §15.14), as an [InputReset] does.
	InputFocus
	// InputReset releases every button that is down, zeroes the axes and
	// forgets the motion of the tick so far.
	// [Input.SetAccepted] queues one, so that a button held through a
	// source that is now masked does not stay down. It is never filtered
	// by source.
	InputReset
	// InputText carries one committed Unicode scalar in X. Every code point
	// fits exactly in float32. Text never changes physical key state.
	InputText
	// InputCompose carries input method composition (preedit) on the
	// keyboard: a [ComposeCode] in Code, with X and Y as that code
	// describes. [ComposeEvents] builds the events for one preedit and
	// [Composition] rebuilds it. Committed text follows a [ComposeEnd] as
	// InputText. Composition never changes physical key state.
	InputCompose
	// InputConnect is controller Pad being connected. X is its [PadFamily].
	InputConnect
	// InputDisconnect is controller Pad going away. It releases the buttons
	// that controller held and zeroes its axes.
	InputDisconnect
	// InputTouch is where finger Code is on the touch screen, X and Y in
	// physical pixels of the window. A press or release of a [DeviceTouch]
	// button carries the place too.
	InputTouch
	// InputTouchCancel is finger Code taken away by the system, as for a
	// gesture of its own. It releases the finger, and must not count as a tap.
	InputTouchCancel
)

// String returns the kind's name as written in code, such as "InputPress".
func (k InputKind) String() string {
	switch k {
	case InputPress:
		return "InputPress"
	case InputRelease:
		return "InputRelease"
	case InputAxis:
		return "InputAxis"
	case InputPointer:
		return "InputPointer"
	case InputMotion:
		return "InputMotion"
	case InputScroll:
		return "InputScroll"
	case InputFocus:
		return "InputFocus"
	case InputReset:
		return "InputReset"
	case InputText:
		return "InputText"
	case InputCompose:
		return "InputCompose"
	case InputConnect:
		return "InputConnect"
	case InputDisconnect:
		return "InputDisconnect"
	case InputTouch:
		return "InputTouch"
	case InputTouchCancel:
		return "InputTouchCancel"
	}
	return fmt.Sprintf("InputKind(%d)", uint8(k))
}

// InputEvent is one event from a device, a replay or an agent. It is a
// plain value: a recorder stores the events a tick applied
// ([InputSnapshot.Events]) and a replay pushes them back with
// [SourceReplay], which rebuilds the same snapshots.
type InputEvent struct {
	Kind   InputKind
	Device InputDevice
	Source InputSource
	// Pad is the controller of a [DeviceGamepad] event, from 1 to [MaxPads].
	// 0 is the first one.
	Pad  uint8
	Code uint16
	X, Y float32
}

// inputBits is one bit per code.
type inputBits [InputCodes / 64]uint64

func (b *inputBits) has(c uint16) bool { return b[c>>6]&(1<<(c&63)) != 0 }
func (b *inputBits) set(c uint16)      { b[c>>6] |= 1 << (c & 63) }
func (b *inputBits) clear(c uint16)    { b[c>>6] &^= 1 << (c & 63) }

// InputSnapshot is the input one simulation tick sees (blueprint §3): the
// buttons that are down, the press and release edges since the previous
// tick, the axes, the pointer, and the motion and scrolling summed since
// the previous tick.
//
// The App takes one at the start of every tick, after the simulation event
// bus swaps and before FixedUpdate runs, from the events queued since the
// previous tick. It is the resource *InputSnapshot: a system declares
// ReadsRes: core.Types(core.T[*core.InputSnapshot]()) and reads it with
// MustResource. Systems outside FixedUpdate see the snapshot of the
// frame's last tick, or of an earlier frame's if this frame ran none.
//
// Systems must not change it. It is only valid until the next tick.
type InputSnapshot struct {
	tick     uint64
	blurred  bool // focus lost; the zero snapshot is focused
	down     [inputDeviceCount]inputBits
	pressed  [inputDeviceCount]inputBits
	released [inputDeviceCount]inputBits
	pads     padStates
	last     uint8 // the controller used last, or 0 for the keyboard and mouse
	lost     bool  // it went away in this tick
	touching bool  // the player used the touch screen last
	touches  [MaxTouches]Touch

	pointerX, pointerY float32
	motionX, motionY   float32
	scrollX, scrollY   float32

	events []InputEvent
}

// Tick returns the tick the snapshot was taken for; 0 before the first.
func (s *InputSnapshot) Tick() uint64 { return s.tick }

// Focused reports whether the window had focus at the end of the tick's
// events. A new Input is focused.
func (s *InputSnapshot) Focused() bool { return !s.blurred }

// Down reports whether button code of device d is down. All controllers count
// as one here; [InputSnapshot.PadDown] looks at a single one.
func (s *InputSnapshot) Down(d InputDevice, code uint16) bool {
	return d < inputDeviceCount && code < InputCodes && s.down[d].has(code)
}

// Pressed reports whether button code of device d went down since the
// previous tick. A press and release that both fall between two ticks
// report Pressed and Released, with Down false: a tap shorter than a tick
// is not lost.
func (s *InputSnapshot) Pressed(d InputDevice, code uint16) bool {
	return d < inputDeviceCount && code < InputCodes && s.pressed[d].has(code)
}

// Released reports whether button code of device d went up since the
// previous tick, including releases made by losing focus.
func (s *InputSnapshot) Released(d InputDevice, code uint16) bool {
	return d < inputDeviceCount && code < InputCodes && s.released[d].has(code)
}

// AnyDown reports whether any button of device d is down.
func (s *InputSnapshot) AnyDown(d InputDevice) bool {
	if d >= inputDeviceCount {
		return false
	}
	n := 0
	for _, w := range s.down[d] {
		n += bits.OnesCount64(w)
	}
	return n > 0
}

// Axis returns gamepad axis i, 0 for an axis out of range. With several
// controllers it is that of the stick pushed furthest.
func (s *InputSnapshot) Axis(i int) float32 {
	if i < 0 || i >= GamepadAxes {
		return 0
	}
	return s.pads.axis(i)
}

// Pointer returns the pointer's last position in the window.
func (s *InputSnapshot) Pointer() (x, y float32) { return s.pointerX, s.pointerY }

// Motion returns the relative pointer motion summed since the previous
// tick, or since the window lost the focus or an [InputReset] in between.
func (s *InputSnapshot) Motion() (dx, dy float32) { return s.motionX, s.motionY }

// Scroll returns the scrolling summed since the previous tick.
func (s *InputSnapshot) Scroll() (dx, dy float32) { return s.scrollX, s.scrollY }

// Events returns the events the tick applied, in order, after filtering by
// source and coalescing. Recording them per tick is enough to rebuild the
// snapshots. The slice is reused by the next tick.
func (s *InputSnapshot) Events() []InputEvent { return s.events }

// begin starts the snapshot of tick: edges, motion, scrolling and events
// are per tick; buttons, axes, pointer and focus carry over.
func (s *InputSnapshot) begin(tick uint64) {
	s.tick = tick
	s.pressed = [inputDeviceCount]inputBits{}
	s.released = [inputDeviceCount]inputBits{}
	s.motionX, s.motionY = 0, 0
	s.scrollX, s.scrollY = 0, 0
	s.lost = false
	s.beginTouches()
	s.events = s.events[:0]
}

// releaseAll releases every button that is down and zeroes the axes and the
// motion so far, which an [ActionMap] forgets too.
func (s *InputSnapshot) releaseAll() {
	s.motionX, s.motionY = 0, 0
	for d := range s.down {
		for w := range s.down[d] {
			s.released[d][w] |= s.down[d][w]
			s.down[d][w] = 0
		}
	}
	s.cancelTouches()
	for i := range s.pads {
		s.pads[i].down, s.pads[i].axes = inputBits{}, [GamepadAxes]float32{}
	}
}

// apply applies one event, already filtered by source.
func (s *InputSnapshot) apply(ev InputEvent) {
	s.note(ev)
	if ev.Device == DeviceTouch {
		s.touch(ev)
	}
	switch ev.Kind {
	case InputPress:
		if ev.Device == DeviceGamepad {
			s.pads[ev.pad()].down.set(ev.Code)
		}
		if !s.down[ev.Device].has(ev.Code) {
			s.down[ev.Device].set(ev.Code)
			s.pressed[ev.Device].set(ev.Code)
		}
	case InputRelease:
		if ev.Device == DeviceGamepad {
			s.pads[ev.pad()].down.clear(ev.Code)
			s.releasePad(ev.Code)
		} else if s.down[ev.Device].has(ev.Code) {
			s.down[ev.Device].clear(ev.Code)
			s.released[ev.Device].set(ev.Code)
		}
	case InputAxis:
		s.pads[ev.pad()].axes[ev.Code] = min(max(ev.X, -1), 1)
	case InputConnect:
		p := &s.pads[ev.pad()]
		p.connected, p.family = true, PadFamily(ev.X)
	case InputDisconnect:
		s.disconnect(ev)
	case InputPointer:
		s.pointerX, s.pointerY = ev.X, ev.Y
	case InputMotion:
		s.motionX += ev.X
		s.motionY += ev.Y
	case InputScroll:
		s.scrollX += ev.X
		s.scrollY += ev.Y
	case InputFocus:
		s.blurred = ev.X == 0
		if s.blurred {
			s.releaseAll()
		}
	case InputReset:
		s.releaseAll()
	}
	s.events = append(s.events, ev)
}

// Input is the App's input queue and snapshot. Window and gamepad plugins,
// replays and agents push events into it from any goroutine; the App
// drains it once per simulation tick into the [InputSnapshot] that tick's
// systems read. Get it with [App.Input].
//
// Push is the only method a goroutine other than the frame's may call,
// together with SetAccepted, Accepted, AppendPending and Dropped.
type Input struct {
	mu      sync.Mutex
	queue   []queuedInput // pushed since the last tick
	spare   []queuedInput // the previous queue, reused
	masked  SourceMask    // sources not accepted; zero accepts all
	dropped uint64

	// The last connect or disconnect of each controller that a masked source
	// sent, for when the source is accepted again. Kind is 0 without one.
	unseen [inputSourceCount][MaxPads]InputEvent

	// away is whether the window said last that it has no focus, also while
	// the hardware was masked.
	away bool

	snap    InputSnapshot
	pending InputStamp
}

// valid reports whether ev can be applied: a known kind, device and code.
func (ev InputEvent) valid() bool {
	if ev.Source >= inputSourceCount || ev.Pad > MaxPads || ev.Pad != 0 && ev.Device != DeviceGamepad {
		return false
	}
	switch ev.Kind {
	case InputPress, InputRelease, InputTouch, InputTouchCancel:
		if ev.Device == DeviceTouch {
			return ev.Code < MaxTouches && ev.X-ev.X == 0 && ev.Y-ev.Y == 0
		}
		return ev.Kind <= InputRelease && ev.Device < inputDeviceCount && ev.Code < InputCodes
	case InputAxis:
		return ev.Device == DeviceGamepad && ev.Code < GamepadAxes && !math.IsNaN(float64(ev.X))
	case InputText:
		return ev.Device == DeviceKeyboard && ev.X >= 0 && ev.X <= utf8.MaxRune && float32(rune(ev.X)) == ev.X && utf8.ValidRune(rune(ev.X))
	case InputCompose:
		return ev.Device == DeviceKeyboard && ev.composeValid()
	case InputPointer, InputMotion, InputScroll, InputFocus, InputReset:
		return true
	case InputConnect:
		return ev.Device == DeviceGamepad && ev.X >= 0 && ev.X < padFamilyCount && float32(uint8(ev.X)) == ev.X
	case InputDisconnect:
		return ev.Device == DeviceGamepad
	}
	return false
}

// flows reports whether ev is of a kind whose events only accumulate (motion,
// scroll) or overwrite (pointer, axis).
func (ev InputEvent) flows() bool {
	switch ev.Kind {
	case InputPointer, InputMotion, InputScroll, InputAxis, InputTouch:
		return true
	}
	return false
}

// coalesces reports whether ev may be merged into prev, an earlier event of
// the same kind, source and target that flows.
func (ev InputEvent) coalesces(prev InputEvent) bool {
	if ev.Kind != prev.Kind || ev.Source != prev.Source {
		return false
	}
	switch ev.Kind {
	case InputPointer, InputMotion, InputScroll:
		return true
	case InputAxis:
		return ev.pad() == prev.pad() && ev.Code == prev.Code
	case InputTouch:
		return ev.Code == prev.Code
	}
	return false
}

// Push queues ev for the next tick. It is safe to call from any goroutine,
// such as the main thread where the window delivers its events.
//
// Pointer, motion, scroll and same-axis events from one source coalesce until
// an event of another kind comes between: motion and scrolling add up, a position or axis value replaces
// the previous one. A run of same-axis events also retains the sample
// closest to zero when it precedes the final sample. This preserves a
// return to a configurable dead zone for both live input and replay.
// An 8 kHz mouse therefore queues one event per tick,
// not one per report.
//
// Push reports false and counts the event in [Input.Dropped] if ev is not
// valid (an unknown kind, device or source, a code out of range or a NaN axis) or the
// queue already holds [MaxQueuedInput] events.
func (in *Input) Push(ev InputEvent) bool {
	return in.PushAt(ev, time.Time{})
}

type queuedInput struct {
	InputEvent
	at time.Time
}

// InputStamp carries the oldest accepted OS event since the last image.
// Timestamps stay out of snapshots, recordings and deterministic state.
type InputStamp struct {
	At   time.Time
	Tick uint64
}

// TakeStamp transfers pending timing to a successfully drawn packet.
// Only the frame driver calls this, before the next update.
func (in *Input) TakeStamp(packetTick uint64) InputStamp {
	if packetTick < in.pending.Tick {
		return InputStamp{}
	}
	stamp := in.pending
	in.pending = InputStamp{}
	return stamp
}

// PushAt is Push with the host's monotonic arrival time. A coalesced
// event retains the earliest stamp so a late report cannot mask a stall.
func (in *Input) PushAt(ev InputEvent, at time.Time) bool {
	if !ev.valid() {
		in.mu.Lock()
		in.dropped++
		in.mu.Unlock()
		return false
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if ev.Kind == InputFocus && ev.Source == SourceHardware {
		in.away = ev.X == 0
	}
	i := in.earlier(ev, len(in.queue))
	if i < 0 {
		return in.enqueue(ev, at)
	}
	prev := &in.queue[i]
	if ev.Kind == InputAxis {
		// The other axes do not matter for this one, so the smallest
		// absolute value is also the closest approach to stick centre.
		if j := in.earlier(ev, i); j >= 0 {
			first := &in.queue[j]
			if math.Abs(float64(ev.X)) <= math.Abs(float64(first.X)) {
				// The new minimum is also the latest sample.
				first.keepEarliest(prev.at)
				first.keepEarliest(at)
				first.X, first.Y = ev.X, ev.Y
				in.queue = slices.Delete(in.queue, i, i+1)
				return true
			}
		} else if math.Abs(float64(ev.X)) > math.Abs(float64(prev.X)) {
			return in.enqueue(ev, at)
		}
	}
	prev.keepEarliest(at)
	switch ev.Kind {
	case InputMotion, InputScroll:
		prev.X += ev.X
		prev.Y += ev.Y
	default:
		prev.X, prev.Y = ev.X, ev.Y
	}
	return true
}

// earlier returns the last event before end that ev may be merged into, or -1.
// It looks past other events that only accumulate or overwrite, as two sticks
// and a mouse send them by turns: their order among each other means nothing.
func (in *Input) earlier(ev InputEvent, end int) int {
	if !ev.flows() {
		return -1
	}
	for i := end - 1; i >= 0; i-- {
		q := in.queue[i].InputEvent
		if ev.coalesces(q) {
			return i
		}
		if q.Source != ev.Source || !q.flows() {
			break
		}
	}
	return -1
}

func (q *queuedInput) keepEarliest(at time.Time) {
	if q.at.IsZero() || (!at.IsZero() && at.Before(q.at)) {
		q.at = at
	}
}

func (in *Input) enqueue(ev InputEvent, at time.Time) bool {
	if len(in.queue) >= MaxQueuedInput {
		in.dropped++
		return false
	}
	in.queue = append(in.queue, queuedInput{ev, at})
	return true
}

// SetAccepted chooses the sources the simulation sees; events from other
// sources are discarded when the next tick drains the queue, or when their
// source is accepted again before that. Only which
// controllers are connected and whether the window has the focus is kept, and
// the simulation learns it in the first tick that accepts their source again.
// That focus replaces what another source said meanwhile. A replay or
// agent mode masks the hardware with Sources(SourceReplay) or
// Sources(SourceAgent) (blueprint §15.14). A change queues an
// [InputReset], so buttons held through a source that is now masked are
// released.
func (in *Input) SetAccepted(m SourceMask) {
	m &= AllSources
	in.mu.Lock()
	defer in.mu.Unlock()
	if ^in.masked&AllSources == m {
		return
	}
	again := in.masked & m
	back := again.Has(SourceHardware)
	in.masked = ^m & AllSources
	// No tick may have run meanwhile, as when an agent stops the clock.
	in.queue = slices.DeleteFunc(in.queue, func(ev queuedInput) bool {
		switch ev.Kind {
		case InputReset, InputConnect, InputDisconnect:
			return false
		}
		return again.Has(ev.Source)
	})
	// These bypass the cap: they are what keeps the snapshot right.
	in.queue = append(in.queue, queuedInput{InputEvent: InputEvent{Kind: InputReset}})
	if back {
		focus := InputEvent{Kind: InputFocus, Source: SourceHardware, X: 1}
		if in.away {
			focus.X = 0
		}
		in.queue = append(in.queue, queuedInput{InputEvent: focus})
	}
}

// Accepted returns the sources the simulation sees.
func (in *Input) Accepted() SourceMask {
	in.mu.Lock()
	defer in.mu.Unlock()
	return ^in.masked & AllSources
}

// Dropped returns the number of events Push refused.
func (in *Input) Dropped() uint64 {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.dropped
}

// Snapshot returns the current snapshot. Systems read it as the resource
// *InputSnapshot instead, which the scheduler's access checks see.
func (in *Input) Snapshot() *InputSnapshot { return &in.snap }

// tick takes the snapshot of tick from the events queued since the
// previous one. It runs on the frame goroutine at the start of a tick.
// After the queue's two buffers have grown to the largest burst, it
// allocates nothing.
func (in *Input) tick(tick uint64) {
	in.mu.Lock()
	q := in.queue
	in.queue = in.spare[:0]
	masked := in.masked
	in.mu.Unlock()

	s := &in.snap
	s.begin(tick)
	for src := range in.unseen {
		if masked.Has(InputSource(src)) {
			continue
		}
		for i, ev := range in.unseen[src] {
			if ev.Kind != 0 {
				s.apply(ev)
				in.unseen[src][i] = InputEvent{}
			}
		}
	}
	for _, ev := range q {
		if ev.Kind != InputReset && masked.Has(ev.Source) {
			if ev.Kind == InputConnect || ev.Kind == InputDisconnect {
				in.unseen[ev.Source][ev.pad()] = ev.InputEvent
			}
			continue
		}
		if !ev.at.IsZero() && (in.pending.At.IsZero() || ev.at.Before(in.pending.At)) {
			in.pending = InputStamp{At: ev.at, Tick: tick}
		}
		s.apply(ev.InputEvent)
	}

	in.mu.Lock()
	in.spare = q[:0]
	in.mu.Unlock()
}

// PendingMotion is the source-filtered look delta waiting for the next
// tick, for presentation on frames where no tick ran. It consumes nothing.
func (in *Input) PendingMotion() (x, y float32) {
	in.mu.Lock()
	defer in.mu.Unlock()
	focused := in.snap.Focused()
	for _, ev := range in.queue {
		if ev.Kind != InputReset && in.masked.Has(ev.Source) {
			continue
		}
		switch ev.Kind {
		case InputMotion:
			if focused {
				x += ev.X
				y += ev.Y
			}
		case InputFocus:
			focused = ev.X != 0
			if !focused {
				x, y = 0, 0
			}
		case InputReset:
			x, y = 0, 0
		}
	}
	return x, y
}

// AppendPending appends the accepted events that wait for the next tick to
// dst, for controls that must also work while the clock is paused. It
// consumes nothing: a later call and the tick itself have the same events
// again, with those that coalesce merged. Any goroutine may call it.
func (in *Input) AppendPending(dst []InputEvent) []InputEvent {
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, ev := range in.queue {
		if ev.Kind == InputReset || !in.masked.Has(ev.Source) {
			dst = append(dst, ev.InputEvent)
		}
	}
	return dst
}

// PendingClick returns the physical position of the first accepted
// primary press in the queue. PreUpdate can hit-test the UI there even
// if the pointer moved again before the tick began.
func (in *Input) PendingClick() (x, y float32, pressed bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	x, y = in.snap.Pointer()
	for _, e := range in.queue {
		if e.Kind != InputReset && in.masked.Has(e.Source) {
			continue
		}
		switch e.Kind {
		case InputPointer:
			x, y = e.X, e.Y
		case InputPress:
			if e.Device == DeviceMouse && e.Code == 0 {
				return x, y, true
			}
		}
	}
	return x, y, false
}
