package core_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

const keyA, keyB, keyW = 0x04, 0x05, 0x1A // HID usage IDs

func press(d core.InputDevice, code uint16) core.InputEvent {
	return core.InputEvent{Kind: core.InputPress, Device: d, Code: code}
}

func release(d core.InputDevice, code uint16) core.InputEvent {
	return core.InputEvent{Kind: core.InputRelease, Device: d, Code: code}
}

// inputApp returns a started App whose FixedUpdate system copies every
// tick's snapshot into the returned slice, through the resource with a
// declared read.
func inputApp(tb testing.TB) (*core.App, *[]snapView) {
	tb.Helper()
	app := core.NewApp()
	if err := app.SetFrameConfig(core.FrameConfig{TickRate: 50}); err != nil {
		tb.Fatal(err)
	}
	seen := new([]snapView)
	err := app.AddSystem(core.FixedUpdate, core.System{
		Name:     "sim.input",
		ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(c *core.SystemCtx) {
			*seen = append(*seen, viewOf(c.MustResource[*core.InputSnapshot]()))
		},
	})
	if err != nil {
		tb.Fatal(err)
	}
	if err := app.Start(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = app.Shutdown() })
	return app, seen
}

// snapView is everything an InputSnapshot reports, as a comparable value.
type snapView struct {
	Tick                    uint64
	Focused                 bool
	Down, Pressed, Released string
	Axes                    [core.GamepadAxes]float32
	PX, PY, MX, MY, SX, SY  float32
	Events                  int
}

func viewOf(s *core.InputSnapshot) snapView {
	v := snapView{Tick: s.Tick(), Focused: s.Focused(), Events: len(s.Events())}
	codes := func(f func(core.InputDevice, uint16) bool) string {
		var out []string
		for _, d := range []core.InputDevice{core.DeviceKeyboard, core.DeviceMouse, core.DeviceGamepad} {
			for c := range uint16(core.InputCodes) {
				if f(d, c) {
					out = append(out, fmt.Sprintf("%s:%#x", d, c))
				}
			}
		}
		return fmt.Sprint(out)
	}
	v.Down, v.Pressed, v.Released = codes(s.Down), codes(s.Pressed), codes(s.Released)
	for i := range v.Axes {
		v.Axes[i] = s.Axis(i)
	}
	v.PX, v.PY = s.Pointer()
	v.MX, v.MY = s.Motion()
	v.SX, v.SY = s.Scroll()
	return v
}

func step(tb testing.TB, app *core.App) {
	tb.Helper()
	if err := (core.ManualDriver{}).Step(app); err != nil {
		tb.Fatal(err)
	}
}

func last(seen *[]snapView) snapView { return (*seen)[len(*seen)-1] }

// TestInputEdges is the exit evidence for the per-tick snapshot's edges:
// a press shows once, a hold stays down, a tap shorter than a tick is not
// lost, key repeat is not a new press, and events wait for the next tick.
func TestInputEdges(t *testing.T) {
	app, seen := inputApp(t)
	in := app.Input()
	kb := core.DeviceKeyboard

	in.Push(press(kb, keyA))
	step(t, app)
	if v := last(seen); v.Down != "[keyboard:0x4]" || v.Pressed != "[keyboard:0x4]" || v.Released != "[]" {
		t.Fatalf("after a press: %+v", v)
	}
	in.Push(press(kb, keyA)) // key repeat
	step(t, app)
	if v := last(seen); v.Down != "[keyboard:0x4]" || v.Pressed != "[]" {
		t.Fatalf("a held key, with repeat: %+v", v)
	}
	in.Push(release(kb, keyA))
	step(t, app)
	if v := last(seen); v.Down != "[]" || v.Released != "[keyboard:0x4]" {
		t.Fatalf("after a release: %+v", v)
	}

	// A tap within one tick reports both edges.
	in.Push(press(kb, keyB))
	in.Push(release(kb, keyB))
	step(t, app)
	if v := last(seen); v.Down != "[]" || v.Pressed != "[keyboard:0x5]" || v.Released != "[keyboard:0x5]" {
		t.Fatalf("a tap within a tick: %+v", v)
	}

	// A frame that runs no tick leaves the events queued for the next.
	in.Push(press(core.DeviceMouse, 0))
	if err := app.Frame(0); err != nil {
		t.Fatal(err)
	}
	if n := len(*seen); n != 4 {
		t.Fatalf("%d ticks ran, want 4", n)
	}
	if app.Input().Snapshot().Down(core.DeviceMouse, 0) {
		t.Fatal("a frame with no tick took a snapshot")
	}
	// A frame that runs two ticks: the edge is the first tick's only.
	if err := app.Frame(40 * ms); err != nil {
		t.Fatal(err)
	}
	got := (*seen)[4:]
	if len(got) != 2 || got[0].Pressed != "[mouse:0x0]" || got[1].Pressed != "[]" || got[1].Down != "[mouse:0x0]" {
		t.Fatalf("two ticks after a press: %+v", got)
	}
	// Outside FixedUpdate the snapshot is the frame's last tick's.
	if s := app.Input().Snapshot(); s.Tick() != got[1].Tick || s.Pressed(core.DeviceMouse, 0) {
		t.Fatalf("the snapshot after the frame is tick %d, want %d", s.Tick(), got[1].Tick)
	}
}

// TestInputFocusLost is §15.14 "focus lost with keys held": losing focus
// releases every button and zeroes the axes.
func TestInputFocusLost(t *testing.T) {
	app, seen := inputApp(t)
	in := app.Input()
	in.Push(press(core.DeviceKeyboard, keyW))
	in.Push(press(core.DeviceMouse, 1))
	in.Push(press(core.DeviceGamepad, 3))
	in.Push(core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: 1, X: 0.75})
	step(t, app)
	if v := last(seen); !v.Focused || v.Axes[1] != 0.75 || v.Down != "[keyboard:0x1a mouse:0x1 gamepad:0x3]" {
		t.Fatalf("before the focus loss: %+v", v)
	}

	in.Push(core.InputEvent{Kind: core.InputFocus, X: 0})
	step(t, app)
	v := last(seen)
	if v.Focused || v.Down != "[]" || v.Axes != [core.GamepadAxes]float32{} {
		t.Fatalf("after the focus loss: %+v", v)
	}
	if v.Released != "[keyboard:0x1a mouse:0x1 gamepad:0x3]" {
		t.Fatalf("the focus loss released %s", v.Released)
	}
	// The window's own release, arriving after the loss, changes nothing.
	in.Push(release(core.DeviceKeyboard, keyW))
	in.Push(core.InputEvent{Kind: core.InputFocus, X: 1})
	step(t, app)
	if v := last(seen); !v.Focused || v.Released != "[]" {
		t.Fatalf("after the focus came back: %+v", v)
	}
}

// TestInputMotionCoalesced is §15.14 "8 kHz mice flooding events": motion
// and scrolling are summed per snapshot and queue one event of each kind.
func TestInputMotionCoalesced(t *testing.T) {
	app, seen := inputApp(t)
	in := app.Input()
	for i := range 8000 {
		in.Push(core.InputEvent{Kind: core.InputMotion, X: 0.5, Y: -0.25})
		in.Push(core.InputEvent{Kind: core.InputMotion, X: 0.5, Y: -0.25})
		if i%1000 == 0 {
			in.Push(core.InputEvent{Kind: core.InputScroll, Y: 1})
		}
		in.Push(core.InputEvent{Kind: core.InputPointer, X: float32(i), Y: 2})
	}
	step(t, app)
	v := last(seen)
	if v.MX != 8000 || v.MY != -4000 || v.SY != 8 || v.PX != 7999 || v.PY != 2 {
		t.Fatalf("summed motion %v,%v scroll %v pointer %v,%v", v.MX, v.MY, v.SY, v.PX, v.PY)
	}
	// Motion, scroll and pointer alternate, and still are one event each.
	if v.Events != 3 {
		t.Fatalf("the tick applied %d events, want 3", v.Events)
	}
	if n := in.Dropped(); n != 0 {
		t.Fatalf("%d events dropped", n)
	}
	// Motion and scrolling are per tick; the pointer carries over.
	step(t, app)
	if v := last(seen); v.MX != 0 || v.SY != 0 || v.PX != 7999 {
		t.Fatalf("the next tick: %+v", v)
	}
}

// TestInputSources is §15.14 "injected input mixes with live devices":
// events are tagged by source, and a replay or agent mode masks the
// hardware, releasing what the hardware held.
func TestInputSources(t *testing.T) {
	app, seen := inputApp(t)
	in := app.Input()
	kb := core.DeviceKeyboard
	if in.Accepted() != core.AllSources {
		t.Fatalf("a new Input accepts %b", in.Accepted())
	}

	in.Push(press(kb, keyA)) // hardware
	step(t, app)
	in.SetAccepted(core.Sources(core.SourceAgent))
	in.Push(press(kb, keyB))
	agent := press(kb, keyW)
	agent.Source = core.SourceAgent
	in.Push(agent)
	step(t, app)
	v := last(seen)
	if v.Down != "[keyboard:0x1a]" || v.Released != "[keyboard:0x4]" {
		t.Fatalf("agent mode: down %s, released %s", v.Down, v.Released)
	}
	// The same mask again queues no reset.
	in.SetAccepted(core.Sources(core.SourceAgent))
	step(t, app)
	if v := last(seen); v.Down != "[keyboard:0x1a]" || v.Events != 0 {
		t.Fatalf("setting the same mask again: %+v", v)
	}
}

// TestInputWhileMasked checks that what a source sent while it was masked
// does not act once it is accepted again, even if no tick ran meanwhile.
func TestInputWhileMasked(t *testing.T) {
	for _, tick := range []bool{true, false} {
		r := newPadRig(t)
		in := r.app.Input()
		r.step(connect(1, core.PadXbox), press(core.DeviceKeyboard, keyW))
		in.SetAccepted(core.Sources(core.SourceAgent))
		for _, ev := range []core.InputEvent{
			press(core.DeviceKeyboard, keyA), release(core.DeviceKeyboard, keyA), press(core.DeviceMouse, 0),
			{Kind: core.InputText, X: 'a'}, {Kind: core.InputScroll, Device: core.DeviceMouse, Y: 1},
			padStick(1, 0, 1), unplug(1), connect(2, core.PadSwitch),
		} {
			in.Push(ev)
		}
		if tick {
			r.step()
		}
		in.SetAccepted(core.AllSources)
		s := r.step(press(core.DeviceKeyboard, keyB))
		if s.Pressed(core.DeviceKeyboard, keyA) || s.AnyDown(core.DeviceMouse) || s.Down(core.DeviceKeyboard, keyW) {
			t.Errorf("tick %v: a press from behind the mask acts: %+v", tick, s.Events())
		}
		if _, y := s.Scroll(); y != 0 || s.Axis(0) != 0 || slices.ContainsFunc(s.Events(), func(ev core.InputEvent) bool { return ev.Kind == core.InputText }) {
			t.Errorf("tick %v: input from behind the mask acts: %+v", tick, s.Events())
		}
		_, one := s.PadConnected(1)
		if _, two := s.PadConnected(2); one || !two {
			t.Errorf("tick %v: controller 1 connected %v, controller 2 %v", tick, one, two)
		}
		if !s.Pressed(core.DeviceKeyboard, keyB) {
			t.Errorf("tick %v: the first press after the mask is lost", tick)
		}
	}
}

// TestInputMaskedControllers checks that a controller that comes or goes while
// its source is masked, as in the photo mode, is known once the source is
// accepted again.
func TestInputMaskedControllers(t *testing.T) {
	r := newPadRig(t)
	in := r.app.Input()
	r.step(connect(1, core.PadXbox), connect(2, core.PadXbox), connect(3, core.PadXbox), padPress(1, 0))

	in.SetAccepted(0)
	r.step(unplug(1), connect(4, core.PadPlayStation), unplug(3))
	s := r.step(connect(3, core.PadSwitch), connect(5, core.PadXbox), unplug(5), padPress(4, 0))
	if _, ok := s.PadConnected(1); !ok || s.PadLost() || len(s.Events()) != 0 {
		t.Fatalf("a masked source changed the snapshot: %+v", s.Events())
	}

	in.SetAccepted(core.AllSources)
	s = r.step(padPress(2, 1))
	for pad, want := range map[int]struct {
		family    core.PadFamily
		connected bool
	}{1: {}, 2: {core.PadXbox, true}, 3: {core.PadSwitch, true}, 4: {core.PadPlayStation, true}, 5: {}} {
		if family, ok := s.PadConnected(pad); family != want.family || ok != want.connected {
			t.Errorf("controller %d: %v, connected %v, want %+v", pad, family, ok, want)
		}
	}
	if !s.PadLost() {
		t.Error("the game does not learn that the controller used last went away")
	}
	if !s.PadDown(2, 1) || s.PadDown(4, 0) {
		t.Error("only what is pressed after the mask may act")
	}
	if s = r.step(); len(s.Events()) != 0 || s.PadLost() {
		t.Errorf("the next tick applied it again: %+v", s.Events())
	}
}

// TestInputMaskedFocus checks that the simulation knows whether the window has
// the focus once the hardware is accepted again, whatever happened to the
// focus while an agent played.
func TestInputMaskedFocus(t *testing.T) {
	focus := func(src core.InputSource, on bool) core.InputEvent {
		ev := core.InputEvent{Kind: core.InputFocus, Source: src}
		if on {
			ev.X = 1
		}
		return ev
	}
	for _, c := range []struct {
		name                  string
		before, agent, during []bool
		tick                  bool // a tick runs while the agent plays
		want                  bool
	}{
		{name: "the window loses it", agent: []bool{true}, during: []bool{false}, tick: true},
		{name: "the window gets it back", before: []bool{false}, during: []bool{true}, tick: true, want: true},
		{name: "the agent said otherwise", before: []bool{false}, agent: []bool{true}, tick: true},
		{name: "no tick meanwhile", before: []bool{false}, agent: []bool{true}},
		{name: "the window never spoke", agent: []bool{false}, tick: true, want: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, _ := inputApp(t)
			in := app.Input()
			push := func(src core.InputSource, all []bool) {
				for _, on := range all {
					in.Push(focus(src, on))
				}
			}
			push(core.SourceHardware, c.before)
			step(t, app)
			in.SetAccepted(core.Sources(core.SourceAgent))
			push(core.SourceAgent, c.agent)
			push(core.SourceHardware, c.during)
			if c.tick {
				step(t, app)
			}
			in.SetAccepted(core.AllSources)
			step(t, app)
			if got := in.Snapshot().Focused(); got != c.want {
				t.Errorf("focused is %v, want %v", got, c.want)
			}
		})
	}
}

// TestInputResetMotion checks that the snapshot forgets the motion before a
// reset or a lost focus, as the action map does.
func TestInputResetMotion(t *testing.T) {
	app, _ := inputApp(t)
	in := app.Input()
	move := func(x float32) { in.Push(core.InputEvent{Kind: core.InputMotion, X: x}) }
	want := func(x float32, when string) {
		t.Helper()
		step(t, app)
		if got, _ := in.Snapshot().Motion(); got != x {
			t.Errorf("%s: motion %v, want %v", when, got, x)
		}
	}
	// The mouse moves while it is masked, and no tick runs meanwhile.
	in.SetAccepted(core.Sources(core.SourceAgent))
	move(5)
	in.SetAccepted(core.AllSources)
	move(2)
	want(2, "a reset")
	move(5)
	in.Push(core.InputEvent{Kind: core.InputFocus, X: 0})
	in.Push(core.InputEvent{Kind: core.InputFocus, X: 1})
	move(3)
	want(3, "a lost focus")
}

// TestInputDropped checks that invalid events and a full queue are counted.
func TestInputDropped(t *testing.T) {
	var in core.Input
	bad := []core.InputEvent{
		{},
		{Kind: core.InputPress, Device: 4},
		{Kind: core.InputPress, Code: core.InputCodes},
		{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: core.GamepadAxes},
		{Kind: core.InputAxis, Device: core.DeviceMouse},
		{Kind: core.InputPress, Source: 7},
		{Kind: core.InputPress, Pad: 1},
		{Kind: core.InputPress, Device: core.DeviceGamepad, Pad: core.MaxPads + 1},
		{Kind: core.InputConnect},
		{Kind: core.InputConnect, Device: core.DeviceGamepad, X: 3},
		{Kind: core.InputDisconnect},
	}
	for _, ev := range bad {
		if in.Push(ev) {
			t.Errorf("Push(%+v) accepted an invalid event", ev)
		}
	}
	for i := range core.MaxQueuedInput {
		if !in.Push(press(core.DeviceKeyboard, uint16(i%2))) {
			t.Fatalf("event %d refused", i)
		}
	}
	if in.Push(press(core.DeviceKeyboard, 0)) {
		t.Fatal("a full queue accepted an event")
	}
	if n := in.Dropped(); n != uint64(len(bad))+1 {
		t.Fatalf("Dropped = %d, want %d", n, len(bad)+1)
	}
}

// TestInputReplay is the determinism evidence: recording each tick's
// Events and pushing them back as a replay, with the hardware masked,
// rebuilds the same snapshots.
func TestInputReplay(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	live, liveSeen := inputApp(t)
	var record [][]core.InputEvent
	random := func() core.InputEvent {
		switch rng.IntN(8) {
		case 0, 1:
			return press(core.InputDevice(rng.IntN(3)), uint16(rng.IntN(6)))
		case 2, 3:
			return release(core.InputDevice(rng.IntN(3)), uint16(rng.IntN(6)))
		case 4:
			return core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Code: uint16(rng.IntN(core.GamepadAxes)), X: rng.Float32()*3 - 1.5}
		case 5:
			return core.InputEvent{Kind: core.InputMotion, X: rng.Float32(), Y: rng.Float32()}
		case 6:
			return core.InputEvent{Kind: core.InputPointer, X: rng.Float32() * 100, Y: rng.Float32() * 100}
		}
		return core.InputEvent{Kind: core.InputFocus, X: float32(rng.IntN(4) % 3)}
	}
	for range 500 {
		for range rng.IntN(6) {
			live.Input().Push(random())
		}
		step(t, live)
		record = append(record, slices.Clone(live.Input().Snapshot().Events()))
	}

	replay, replaySeen := inputApp(t)
	replay.Input().SetAccepted(core.Sources(core.SourceReplay))
	replay.Input().Push(press(core.DeviceKeyboard, keyA)) // hardware noise, masked
	step(t, replay)                                       // applies the mask's reset
	*replaySeen = (*replaySeen)[:0]
	for i, evs := range record {
		for _, ev := range evs {
			ev.Source = core.SourceReplay
			replay.Input().Push(ev)
		}
		replay.Input().Push(press(core.DeviceKeyboard, keyA)) // more hardware noise
		step(t, replay)
		want, got := (*liveSeen)[i], (*replaySeen)[i]
		want.Tick, got.Tick = 0, 0
		if want != got {
			t.Fatalf("tick %d: replay %+v, live %+v", i+1, got, want)
		}
	}
}

// TestInputZeroAllocs checks that pushing and taking snapshots allocates
// nothing once the buffers have grown.
func TestInputZeroAllocs(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Shutdown() }()
	in := app.Input()
	allocs := testing.AllocsPerRun(200, func() {
		in.Push(press(core.DeviceKeyboard, keyA))
		in.Push(core.InputEvent{Kind: core.InputMotion, X: 1})
		in.Push(core.InputEvent{Kind: core.InputMotion, X: 1})
		in.Push(release(core.DeviceKeyboard, keyA))
		if err := (core.ManualDriver{}).Step(app); err != nil {
			panic(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("a tick with input allocates %v times, want 0", allocs)
	}
}

// TestInputConcurrentPush runs pushes from other goroutines while frames
// run; with -race it checks the queue's locking.
func TestInputConcurrentPush(t *testing.T) {
	app, seen := inputApp(t)
	var wg sync.WaitGroup
	const per = 2000
	for g := range 4 {
		wg.Go(func() {
			for i := range per {
				ev := press(core.DeviceKeyboard, uint16(g))
				if i%2 == 1 {
					ev.Kind = core.InputRelease
				}
				app.Input().Push(ev)
			}
		})
	}
	for range 50 {
		step(t, app)
	}
	wg.Wait()
	step(t, app)
	if v := last(seen); v.Down != "[]" {
		t.Fatalf("every press was released, yet %s is down", v.Down)
	}
}

func TestInputText(t *testing.T) {
	app, seen := inputApp(t)
	send := func(x float32) bool {
		return app.Input().Push(core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: x})
	}
	for _, r := range "給水𐐀" {
		if !send(float32(r)) {
			t.Fatal(r)
		}
	}
	for _, x := range []float32{-1, 1.25, 0xd800, 0x110000} {
		if send(x) {
			t.Fatal("invalid scalar", x)
		}
	}
	step(t, app)
	if v := last(seen); v.Events != 3 || v.Down != "[]" || v.Pressed != "[]" {
		t.Fatal(v)
	}
}

func TestReplayAxisNeutralEdge(t *testing.T) {
	app, _ := inputApp(t)
	in := app.Input()
	for _, x := range []float32{0, .5, 1} {
		in.Push(core.InputEvent{Kind: core.InputAxis, Device: core.DeviceGamepad, Source: core.SourceReplay, X: x})
	}
	step(t, app)
	events := in.Snapshot().Events()
	if len(events) != 2 || events[0].X != 0 || events[1].X != 1 {
		t.Fatalf("neutral edge lost: %v", events)
	}
}

// Events of a paused clock can be looked at, and the tick still gets them.
func TestInputAppendPending(t *testing.T) {
	app, seen := inputApp(t)
	in := app.Input()
	press := core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 4}
	in.Push(press)
	masked := press
	masked.Source = core.SourceAgent
	in.SetAccepted(core.Sources(core.SourceHardware))
	in.Push(masked)
	for range 2 {
		got := in.AppendPending(nil)
		if len(got) != 2 || got[0] != press || got[1].Kind != core.InputReset {
			t.Fatalf("pending %+v", got)
		}
	}
	step(t, app)
	if v := last(seen); v.Pressed == "[]" || len(in.AppendPending(nil)) != 0 {
		t.Fatalf("after the tick: %+v, %v", v, in.AppendPending(nil))
	}
}
