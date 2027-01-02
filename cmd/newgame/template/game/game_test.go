package game

import (
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// leg holds keys for a number of ticks.
type leg struct {
	ticks int
	keys  []platform.Key
}

// play runs a route without a window and returns the state hash of every
// tick.
func play(t *testing.T, route []leg) (*Game, []uint64) {
	t.Helper()
	g := &Game{}
	app := trogon.NewSimulation(g)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	var hashes []uint64
	for _, l := range route {
		push := func(kind core.InputKind) {
			for _, key := range l.keys {
				app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: key})
			}
		}
		push(core.InputPress)
		for i := range l.ticks {
			if i == l.ticks-1 {
				push(core.InputRelease)
			}
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
			hashes = append(hashes, g.World.StateHash())
		}
	}
	return g, hashes
}

var allBeacons = []leg{
	{60, []platform.Key{platform.KeyD, platform.KeyW}},
	{20, []platform.Key{platform.KeyD}},
	{70, []platform.Key{platform.KeyD, platform.KeyS}},
	{90, []platform.Key{platform.KeyA, platform.KeyS}},
}

func TestRouteWins(t *testing.T) {
	if g, _ := play(t, allBeacons); !g.Won() {
		t.Fatalf("lit %v", g.Lit)
	}
	if g, _ := play(t, allBeacons[:2]); g.Won() {
		t.Fatal("won half way")
	}
}

// A controller plays the same game, and half a stick walks at half the speed.
func TestController(t *testing.T) {
	walk := func(x, y float32, buttons ...uint16) (*Game, float32) {
		g := &Game{}
		app := trogon.NewSimulation(g)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := app.Shutdown(); err != nil {
				t.Error(err)
			}
		}()
		push := func(ev core.InputEvent) {
			ev.Device, ev.Pad = core.DeviceGamepad, 2 // any of them
			app.Input().Push(ev)
		}
		st, _ := world.StoreOf(g.World)
		at := func() float32 { return st.Get(g.Player, world.TransformComponentID).(*world.Transform).Position[0] }
		from := at()
		push(core.InputEvent{Kind: core.InputAxis, Code: platform.PadLeftX, X: x})
		push(core.InputEvent{Kind: core.InputAxis, Code: platform.PadLeftY, X: y})
		for _, b := range buttons {
			push(core.InputEvent{Kind: core.InputPress, Code: b})
		}
		for range 30 {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		return g, at() - from
	}
	_, full := walk(1, 0)
	_, half := walk(.5, 0)
	_, pad := walk(0, 0, platform.PadRight)
	if full < 1.9 || full > 2.1 || half < full*.45 || half > full*.55 || pad != full {
		t.Fatalf("walked %v, %v with half a stick and %v with the d-pad", full, half, pad)
	}
}

// Every button of the controls has a name on a controller.
func TestControlsHaveLabels(t *testing.T) {
	m, err := core.ParseActionMap([]byte(controls))
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"move.forward", "move.back", "move.left", "move.right", "run", "use", "search", "focus"} {
		code, ok := m.FirstBinding("play", action, core.DeviceGamepad)
		if !ok || platform.PadLabel(core.PadXbox, code) == "" {
			t.Errorf("%s has no button", action)
		}
	}
}

// The same keys give the same game, tick by tick. When this fails, the
// first tick that differs is where to look.
func TestRouteRepeats(t *testing.T) {
	_, first := play(t, allBeacons)
	_, second := play(t, allBeacons)
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("tick %d differs", i+1)
		}
	}
}
