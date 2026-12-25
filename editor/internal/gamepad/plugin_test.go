package gamepad

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/trogonengine/trogon/core"
)

// TestDeadzoneRadial: 0.12 of the stick's travel gives 0 and 0.20 gives
// 0.09, in every direction, and no position gives more than 1.
func TestDeadzoneRadial(t *testing.T) {
	for deg := range 360 {
		sin, cos := math.Sincos(float64(deg) * math.Pi / 180)
		at := func(r float64) (x, y float32) {
			return Deadzone(float32(r*cos), float32(r*sin), DefaultDeadzone)
		}
		if x, y := at(.1199); x != 0 || y != 0 {
			t.Fatalf("%d°: %v, %v inside the dead zone", deg, x, y)
		}
		x, y := at(.20)
		if l := math.Hypot(float64(x), float64(y)); math.Round(l*100) != 9 || math.Abs(float64(x)-l*cos) > 1e-6 || math.Abs(float64(y)-l*sin) > 1e-6 {
			t.Fatalf("%d°: 0.20 gives %v, %v (length %v)", deg, x, y, l)
		}
		x, y = at(1)
		if l := math.Hypot(float64(x), float64(y)); l > 1 || l < .99999 {
			t.Fatalf("%d°: full travel gives length %v", deg, l)
		}
	}
	if x, y := Deadzone(.12, 0, DefaultDeadzone); x != 0 || y != 0 {
		t.Fatalf("0.12 gives %v, %v", x, y)
	}
	// Square sticks reach 1 on both axes; the result stays on the circle.
	for i := -100; i <= 100; i++ {
		for j := -100; j <= 100; j++ {
			x, y := Deadzone(float32(i)/100, float32(j)/100, DefaultDeadzone)
			if l := math.Hypot(float64(x), float64(y)); l > 1 {
				t.Fatalf("(%d, %d) gives length %v", i, j, l)
			}
		}
	}
	nan := float32(math.NaN())
	if x, y := Deadzone(nan, 1, DefaultDeadzone); x != 0 || y != 0 {
		t.Fatal("NaN passed through")
	}
}

// fakeSource hands events to the plugin when the test says so.
type fakeSource struct{ emit chan func(Event) }

func (s *fakeSource) Run(ctx context.Context, emit func(Event)) error {
	s.emit <- emit
	<-ctx.Done()
	return nil
}

type rig struct {
	t    *testing.T
	app  *core.App
	p    *Plugin
	emit func(Event)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	src := &fakeSource{make(chan func(Event), 1)}
	r := &rig{t: t, p: New(Config{Source: src})}
	r.app = core.NewApp(r.p)
	if err := r.app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	r.emit = <-src.emit
	return r
}

// connect connects an Xbox pad, or a DualSense.
func (r *rig) connect(id string, family Family) {
	r.t.Helper()
	name := "xbox"
	stick := AxisRange{0, -32768, 32767}
	if family == PlayStation {
		name = "dualsense"
	}
	d := fixture(r.t, name)[0]
	d.ID = id
	hat := AxisRange{0, -1, 1}
	r.emit(Event{Kind: Connected, Pad: id, Device: &d, Axes: map[uint16]AxisRange{
		absX: stick, absY: stick, absRX: stick, absRY: stick, absZ: {0, 0, 1000}, absRZ: {0, 0, 1000}, absHat0X: hat, absHat0Y: hat,
	}})
}

func (r *rig) key(id string, code uint16, v int32) {
	r.emit(Event{Kind: Changed, Pad: id, Type: evKey, Code: code, Value: v, At: time.Now()})
}

// axis moves an axis to v of its travel.
func (r *rig) axis(id string, code uint16, v float64) {
	raw := int32(math.Round(v*32767.5 - .5))
	if code == absZ || code == absRZ {
		raw = int32(v * 1000)
	}
	r.emit(Event{Kind: Changed, Pad: id, Type: evAbs, Code: code, Value: raw, At: time.Now()})
}

// tick runs one tick and returns its snapshot.
func (r *rig) tick() *core.InputSnapshot {
	r.t.Helper()
	if err := (core.ManualDriver{}).Step(r.app); err != nil {
		r.t.Fatal(err)
	}
	return r.app.Input().Snapshot()
}

func (r *rig) expect(what string, down []uint16, pressed []uint16, axes [4]float32) {
	r.t.Helper()
	s := r.tick()
	for code := range uint16(32) {
		has := func(list []uint16) bool {
			for _, c := range list {
				if c == code {
					return true
				}
			}
			return false
		}
		if s.Down(core.DeviceGamepad, code) != has(down) {
			r.t.Errorf("%s: button %d down %v", what, code, !has(down))
		}
		if s.Pressed(core.DeviceGamepad, code) != has(pressed) {
			r.t.Errorf("%s: button %d pressed %v", what, code, !has(pressed))
		}
	}
	for i, want := range axes {
		if got := s.Axis(i); math.Abs(float64(got-want)) > .001 {
			r.t.Errorf("%s: axis %d is %v, want %v", what, i, got, want)
		}
	}
}

func TestPadFeedsInput(t *testing.T) {
	r := newRig(t)
	r.connect("a", Xbox)
	r.expect("connected", nil, nil, [4]float32{})
	r.key("a", btnSouth, 1)
	r.expect("press", []uint16{0}, []uint16{0}, [4]float32{})
	r.key("a", btnSouth, 2) // autorepeat
	r.expect("held", []uint16{0}, nil, [4]float32{})
	r.key("a", btnSouth, 0)
	r.key("a", btnEast, 1)
	r.key("a", btnEast, 0)
	r.expect("a tap within a tick keeps its edge", nil, []uint16{1}, [4]float32{})
	r.axis("a", absRY, -1)
	r.expect("look up", nil, nil, [4]float32{0, 0, 0, -1})

	// One event per axis and tick, however many the pad sent, stamped with
	// the first.
	for i := range 500 {
		r.axis("a", absRX, .5+float64(i%2)/10)
		r.axis("a", absRY, -.5)
	}
	if n := len(r.tick().Events()); n != 2 {
		t.Errorf("%d events for one tick of stick motion", n)
	}
	if r.app.Input().TakeStamp(r.app.Time().Tick).At.IsZero() {
		t.Error("no arrival time for the latency measurement")
	}
}

// TestTriggerHysteresis: a trigger goes down at 0.30 and up at 0.20, and
// resting between the two changes nothing.
func TestTriggerHysteresis(t *testing.T) {
	r := newRig(t)
	r.connect("a", Xbox)
	for _, step := range []struct {
		v    float64
		down bool
	}{{.29, false}, {.31, true}, {.25, true}, {.29, true}, {.21, true}, {.19, false}, {.29, false}, {1, true}, {0, false}} {
		r.axis("a", absRZ, step.v)
		if s := r.tick(); s.Down(core.DeviceGamepad, ButtonRT) != step.down || s.Down(core.DeviceGamepad, ButtonLT) {
			t.Errorf("trigger at %v: down %v", step.v, !step.down)
		}
	}
}

// TestStickDirections: the left stick gives one direction button at a time,
// and a stick on the diagonal does not flutter between two.
func TestStickDirections(t *testing.T) {
	r := newRig(t)
	r.connect("a", Xbox)
	for _, step := range []struct {
		x, y float64
		want []uint16
	}{
		{0, .3, nil}, {0, .7, []uint16{ButtonStickDown}}, {0, .5, []uint16{ButtonStickDown}},
		{.75, .7, []uint16{ButtonStickDown}}, {.7, .75, []uint16{ButtonStickDown}},
		{.9, .2, []uint16{ButtonStickRight}}, {0, 0, nil},
		{-1, 0, []uint16{ButtonStickLeft}}, {0, -1, []uint16{ButtonStickUp}}, {0, 0, nil},
	} {
		r.axis("a", absX, step.x)
		r.axis("a", absY, step.y)
		s := r.tick()
		for code := uint16(ButtonStickUp); code <= ButtonStickRight; code++ {
			want := len(step.want) == 1 && step.want[0] == code
			if s.Down(core.DeviceGamepad, code) != want {
				t.Errorf("stick at %v, %v: button %d down %v", step.x, step.y, code, !want)
			}
		}
	}
}

// TestPadIgnoredWhenUnfocused: nothing arrives while the window is
// unfocused, and after it has the focus again a button or a stick that
// never went back to neutral gives neither an edge nor a value.
func TestPadIgnoredWhenUnfocused(t *testing.T) {
	for _, mode := range []string{"focus event", "app state"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t)
			actions, err := core.ParseActionMap([]byte(`{"move_axes":[0,1],"contexts":[{"name":"play","enabled":true,"bindings":[
				{"device":"gamepad","code":0,"action":"interact"},{"device":"gamepad","code":1,"action":"drop"}]}]}`))
			if err != nil {
				t.Fatal(err)
			}
			step := func() core.ActionSnapshot { return actions.Step(r.tick(), core.InputCapture{}) }
			focus := func(on bool) {
				x, st := float32(0), core.AppUnfocused
				if on {
					x, st = 1, core.AppActive
				}
				if mode == "app state" {
					if err := r.app.SetAppState(st); err != nil {
						t.Fatal(err)
					}
				}
				r.app.Input().Push(core.InputEvent{Kind: core.InputFocus, X: x})
			}
			quiet := func(what string) {
				t.Helper()
				if s := step(); s.Down|s.Pressed != 0 || s.MoveX != 0 || s.MoveY != 0 {
					t.Errorf("%s: %+v", what, s)
				}
			}
			r.connect("a", Xbox)
			r.key("a", btnSouth, 1)
			r.axis("a", absX, .8)
			if s := step(); s.Pressed != actions.Action("interact") || s.MoveX < .7 {
				t.Fatalf("focused: %+v", s)
			}
			focus(false)
			quiet("focus lost")
			r.key("a", btnEast, 1)
			r.axis("a", absY, -1)
			quiet("unfocused")
			if s := r.app.Input().Snapshot(); s.AnyDown(core.DeviceGamepad) || s.Axis(0) != 0 || s.Axis(1) != 0 {
				t.Error("the raw snapshot sees the pad while unfocused")
			}
			focus(true)
			quiet("refocused")
			r.axis("a", absY, 0) // one axis back, the other still pushed
			quiet("half neutral")
			r.axis("a", absY, -.9)
			quiet("pushed again without neutral")
			r.key("a", btnSouth, 2)
			quiet("autorepeat")

			r.key("a", btnSouth, 0)
			r.key("a", btnEast, 0)
			r.axis("a", absX, 0)
			r.axis("a", absY, 0)
			quiet("neutral")
			r.key("a", btnSouth, 1)
			r.axis("a", absX, .8)
			if s := step(); s.Pressed != actions.Action("interact") || s.MoveX < .7 {
				t.Errorf("after neutral: %+v", s)
			}
		})
	}
}

// TestConnectHeld: a button held and a stick pushed while the pad connects
// give nothing until let go.
func TestConnectHeld(t *testing.T) {
	r := newRig(t)
	d := fixture(t, "xbox")[0]
	r.emit(Event{Kind: Connected, Pad: "a", Device: &d, Axes: map[uint16]AxisRange{absX: {100, -100, 100}, absY: {0, -100, 100}, absRX: {0, -100, 100}, absRY: {0, -100, 100}}})
	r.expect("pushed while connecting", nil, nil, [4]float32{})
	r.emit(Event{Kind: Changed, Pad: "a", Type: evAbs, Code: absX, Value: 0})
	r.emit(Event{Kind: Changed, Pad: "a", Type: evAbs, Code: absX, Value: 100})
	r.expect("pushed again", []uint16{ButtonStickRight}, []uint16{ButtonStickRight}, [4]float32{1})
}

// TestDisconnectReleases: a pad that goes away releases what it held, and
// is reported once; a pad that Steam took over is not reported.
func TestDisconnectReleases(t *testing.T) {
	r := newRig(t)
	r.connect("a", Xbox)
	r.connect("b", PlayStation)
	r.key("a", btnSouth, 1)
	r.key("b", btnSouth, 1)
	r.axis("a", absX, 1)
	r.expect("both", []uint16{0, ButtonStickRight}, []uint16{0, ButtonStickRight}, [4]float32{1})
	r.emit(Event{Kind: Disconnected, Pad: "a"})
	r.expect("one gone", []uint16{0}, nil, [4]float32{})
	if !r.p.TakeDisconnect() || r.p.TakeDisconnect() || r.p.Connected() != 1 {
		t.Error("want one disconnect and one pad left")
	}
	r.emit(Event{Kind: Hidden, Pad: "b"})
	r.emit(Event{Kind: Disconnected, Pad: "b"}) // of a pad no longer read
	r.expect("none left", nil, nil, [4]float32{})
	if r.p.TakeDisconnect() || r.p.Connected() != 0 {
		t.Error("a hidden pad counts as disconnected")
	}
}

// TestDisconnectIdle: a pad that lies unused beside another one goes away
// unreported, and the prompts keep the symbols of the one in use.
func TestDisconnectIdle(t *testing.T) {
	r := newRig(t)
	r.connect("idle", Xbox)
	r.connect("used", PlayStation)
	r.connect("other", Xbox)
	r.key("used", btnSouth, 1)
	r.tick()
	for _, id := range []string{"other", "idle"} {
		r.emit(Event{Kind: Disconnected, Pad: id})
		r.tick()
		if r.p.TakeDisconnect() || r.p.Family() != PlayStation {
			t.Errorf("%s gone: reported, or family %s", id, r.p.Family())
		}
	}
	r.emit(Event{Kind: Disconnected, Pad: "used"})
	r.tick()
	if !r.p.TakeDisconnect() {
		t.Error("the pad in use went away unreported")
	}
}

func TestFamilyFollowsLastUsed(t *testing.T) {
	r := newRig(t)
	want := func(f Family) {
		t.Helper()
		if r.tick(); r.p.Family() != f {
			t.Errorf("family %s, want %s", r.p.Family(), f)
		}
	}
	r.connect("ps", PlayStation)
	want(PlayStation)
	r.connect("x", Xbox)
	want(PlayStation)
	r.axis("x", absX, .05) // noise
	want(PlayStation)
	r.key("x", btnSouth, 1)
	want(Xbox)
	r.key("ps", btnEast, 1)
	want(PlayStation)
	r.key("x", btnSouth, 0)
	want(PlayStation)
}

// TestLostEvents: after the kernel or a long frame dropped events, nothing
// stays stuck.
func TestLostEvents(t *testing.T) {
	r := newRig(t)
	r.connect("a", Xbox)
	r.key("a", btnSouth, 1)
	r.axis("a", absX, 1)
	r.tick()
	for range maxQueued + 10 {
		r.axis("a", absY, .9)
	}
	r.key("a", btnSouth, 0) // dropped
	r.expect("overflow", nil, nil, [4]float32{})
	r.emit(Event{Kind: Resynced, Pad: "a", Axes: map[uint16]AxisRange{absX: {0, -100, 100}, absY: {-100, -100, 100}}})
	r.expect("resynced", []uint16{ButtonStickUp}, []uint16{ButtonStickUp}, [4]float32{0, -1})
}

// TestPollAllocates nothing once its queues have grown.
func TestPollAllocatesNothing(t *testing.T) {
	r := newRig(t)
	r.connect("a", Xbox)
	step := func() {
		r.axis("a", absX, .5)
		r.key("a", btnSouth, 1)
		r.axis("a", absX, .6)
		r.key("a", btnSouth, 0)
		if err := (core.ManualDriver{}).Step(r.app); err != nil {
			t.Fatal(err)
		}
	}
	step()
	step()
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Errorf("%v allocations a frame", n)
	}
}

// TestLabels: every button has a label in every family, by position, made
// of characters the game's font has.
func TestLabels(t *testing.T) {
	for _, tc := range []struct {
		f      Family
		code   uint16
		button bool
		want   string
	}{
		{Xbox, 0, true, "A"}, {PlayStation, 0, true, "×"}, {Switch, 0, true, "B"},
		{Xbox, 2, true, "X"}, {PlayStation, 2, true, "□"}, {Switch, 2, true, "Y"},
		{Xbox, 7, true, "RT"}, {PlayStation, 7, true, "R2"}, {Switch, 7, true, "ZR"},
		{Xbox, 9, true, "Menu"}, {PlayStation, 9, true, "Options"}, {Switch, 9, true, "+"},
		{Xbox, 0, false, "LS"}, {Switch, 3, false, "RS"}, {Xbox, 4, false, ""},
		{Xbox, 18, true, ""}, {Xbox, 99, true, ""}, {Family(9), 1, true, "B"},
	} {
		if got := Label(tc.f, tc.code, tc.button); got != tc.want {
			t.Errorf("%s %d (button %v): %q, want %q", tc.f, tc.code, tc.button, got, tc.want)
		}
	}
	// The game's font (Inter) has these and no others of their kind: it has
	// no U+2715, for one. Check the font before adding a symbol here.
	const symbols = "×○□△↑↓←→−"
	for f := Xbox; f <= Switch; f++ {
		for code := range uint16(standardButtons) {
			l := Label(f, code, true)
			if l == "" {
				t.Errorf("%s button %d has no label", f, code)
			}
			for _, c := range l {
				if c > unicode.MaxASCII && !strings.ContainsRune(symbols, c) {
					t.Errorf("%s button %d: %q may not be in the font", f, code, c)
				}
			}
		}
	}
}
