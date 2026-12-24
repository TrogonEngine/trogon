package game

import (
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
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
