package core_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// stepOnlyApp starts an App with the test schema and a step-only play
// world "ws" whose batches land in st.
func stepOnlyApp(t *testing.T, st *store) (*core.App, *core.World) {
	t.Helper()
	app, _ := worldApp(t, core.WorldPlay, st)
	ws, err := app.CreateWorld(core.WorldConfig{Name: "ws", Mode: core.WorldPlay, Seed: 7, StepOnly: true, StateHashInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	return app, ws
}

func stepApp(t *testing.T, app *core.App, n int) {
	t.Helper()
	for range n {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
}

// TestStepOnlyWorldTicksOnRequest: a step-only world skips the App's free
// ticks; each requested tick runs once, on an App tick, advancing its own
// tick, draining its batches and taking its automatic hash.
func TestStepOnlyWorldTicksOnRequest(t *testing.T) {
	st := newStore(entA)
	app, ws := stepOnlyApp(t, st)
	var hashed []uint64
	ws.OnStateHash(func(r core.StateHashRecord) { hashed = append(hashed, r.Tick) })
	if _, err := ws.Commands().Submit(&core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(entA, bodyID, fHealth, core.Float32Value(7)),
	}}); err != nil {
		t.Fatal(err)
	}
	h0 := ws.StateHash()
	stepApp(t, app, 10)
	if ws.Tick() != 0 || app.Clock().Tick() != 10 || ws.StateHash() != h0 || len(hashed) != 0 || ws.Ticking() {
		t.Fatalf("free ticks moved the step-only world: tick %d, app %d, hashes %v", ws.Tick(), app.Clock().Tick(), hashed)
	}
	if ws.Commands().Pending() != 1 || st.fields[ref(entA, fHealth)] != core.Float32Value(100) {
		t.Fatal("a batch for the step-only world's next tick applied on a free tick")
	}
	if err := ws.RequestTicks(3); err != nil {
		t.Fatal(err)
	}
	stepApp(t, app, 10)
	if ws.Tick() != 3 || ws.PendingTicks() != 0 || app.Clock().Tick() != 20 {
		t.Fatalf("after 3 requested ticks: tick %d, pending %d, app %d", ws.Tick(), ws.PendingTicks(), app.Clock().Tick())
	}
	if len(hashed) != 3 || hashed[0] != 1 || hashed[2] != 3 {
		t.Errorf("automatic hashes at %v, want its own ticks 1..3", hashed)
	}
	if st.fields[ref(entA, fHealth)] != core.Float32Value(7) {
		t.Error("the queued batch did not apply on the world's first tick")
	}
	// A batch for a tick of its own: tick 3 has run, tick 4 has not.
	set := []core.Command{core.SetField(entA, bodyID, fHealth, core.Float32Value(9))}
	if _, err := ws.Commands().Submit(&core.Batch{Author: agent, Tick: 3, Commands: set}); core.CodeOf(err) != core.CodeInvalid {
		t.Errorf("batch for a past tick of the world: %v", err)
	}
	if _, err := ws.Commands().Submit(&core.Batch{Author: agent, Tick: 4, Commands: set}); err != nil {
		t.Errorf("batch for the world's next tick (the App is at 20): %v", err)
	}
}

// TestStepOnlyHashIgnoresAppClock: the same steps give the same hash
// however many free ticks the App ran before and between them, and
// SetTick rewinds the world without touching the App's clock.
func TestStepOnlyHashIgnoresAppClock(t *testing.T) {
	run := func(free []int) (uint64, *core.App, *core.World) {
		app, ws := stepOnlyApp(t, newStore(entA))
		for _, n := range free {
			stepApp(t, app, n)
			if err := ws.RequestTicks(2); err != nil {
				t.Fatal(err)
			}
			stepApp(t, app, 2)
		}
		return ws.StateHash(), app, ws
	}
	a, _, _ := run([]int{0, 0, 0})
	b, app, ws := run([]int{37, 5, 101})
	if a != b {
		t.Fatalf("hash depends on the App's clock: %x vs %x", a, b)
	}
	if ws.Tick() != 6 {
		t.Fatalf("tick %d, want 6", ws.Tick())
	}
	at := app.Clock().Tick()
	if err := ws.SetTick(2); err != nil {
		t.Fatal(err)
	}
	if ws.Tick() != 2 || app.Clock().Tick() != at {
		t.Errorf("SetTick: world %d, app %d (was %d)", ws.Tick(), app.Clock().Tick(), at)
	}
}

// TestStepOnlyRunsWhilePaused: ticks requested of a step-only world run
// while the App's clock is paused; the App's other play worlds run with
// them, as for any requested clock tick.
func TestStepOnlyRunsWhilePaused(t *testing.T) {
	app, ws := stepOnlyApp(t, newStore(entA))
	app.Clock().SetPaused(true)
	if err := app.Frame(100 * ms); err != nil {
		t.Fatal(err)
	}
	if ws.Tick() != 0 {
		t.Fatal("a paused App ticked the step-only world")
	}
	if err := ws.RequestTicks(2); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := app.Frame(16 * ms); err != nil {
			t.Fatal(err)
		}
	}
	if ws.Tick() != 2 {
		t.Errorf("paused App: step-only world at tick %d, want 2", ws.Tick())
	}
}

// TestStepOnlyRunsWhileHeld: they also run when something else keeps the
// clock from ticking, or stops it after the request.
func TestStepOnlyRunsWhileHeld(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(*core.App) error
	}{
		{"held by the app state", func(app *core.App) error { return app.SetAppState(core.AppSuspended) }},
		{"paused", func(app *core.App) error { app.Clock().SetPaused(true); return nil }},
		{"time scale 0", func(app *core.App) error { return app.Clock().SetTimeScale(0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, ws := stepOnlyApp(t, newStore(entA))
			if err := ws.RequestTicks(6); err != nil {
				t.Fatal(err)
			}
			if err := tc.stop(app); err != nil {
				t.Fatal(err)
			}
			for range 10 {
				if err := app.Frame(16 * ms); err != nil {
					t.Fatal(err)
				}
			}
			if ws.Tick() != 6 || ws.PendingTicks() != 0 || app.Clock().Tick() != 6 {
				t.Errorf("the world is at tick %d with %d to come, the App at %d, want 6, 0 and 6", ws.Tick(), ws.PendingTicks(), app.Clock().Tick())
			}
		})
	}
}

// TestStepOnlyRefused: only a play world can be step-only, and only a
// step-only world takes tick requests and SetTick.
func TestStepOnlyRefused(t *testing.T) {
	app, w := worldApp(t, core.WorldPlay, newStore(entA))
	if _, err := app.CreateWorld(core.WorldConfig{Name: "e", Mode: core.WorldEdit, StepOnly: true}); err == nil {
		t.Error("a step-only edit world was created")
	}
	if w.StepOnly() || w.RequestTicks(1) == nil || w.SetTick(3) == nil {
		t.Error("a free-running world took step-only calls")
	}
	if w.Tick() != app.Clock().Tick() {
		t.Error("a free-running world's tick is not the App's")
	}
	_, ws := stepOnlyApp(t, newStore(entA))
	if ws.RequestTicks(-1) == nil {
		t.Error("a negative tick request was taken")
	}
}

// TestStepOnlyInput: a step-only world has its own input. What is pushed
// to it waits through the App's free ticks and applies on the world's own
// next tick; the App's input never sees it, nor the world the App's. A
// held button is in the world's state hash, and a saved snapshot restores.
func TestStepOnlyInput(t *testing.T) {
	app, ws := stepOnlyApp(t, newStore(entA))
	if ws.Input() == app.Input() {
		t.Fatal("a step-only world shares the App's input")
	}
	press := core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 4, Source: core.SourceAgent}
	human := core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: 9, Source: core.SourceHardware}
	ws.Input().Push(press)
	app.Input().Push(human)
	h0 := ws.StateHash()
	stepApp(t, app, 5)
	if ws.InputSnapshot().Down(core.DeviceKeyboard, 4) || app.Input().Snapshot().Down(core.DeviceKeyboard, 4) {
		t.Fatal("the world's input applied on a free tick, or reached the App's")
	}
	if !app.Input().Snapshot().Down(core.DeviceKeyboard, 9) {
		t.Fatal("the App's own input did not apply")
	}
	saved := ws.Input().SaveSnapshot()
	if err := ws.RequestTicks(1); err != nil {
		t.Fatal(err)
	}
	stepApp(t, app, 3)
	in := ws.InputSnapshot()
	if !in.Pressed(core.DeviceKeyboard, 4) || in.Tick() != 1 || in.Down(core.DeviceKeyboard, 9) {
		t.Fatalf("world snapshot at tick %d: pressed %v, human key %v", in.Tick(), in.Pressed(core.DeviceKeyboard, 4), in.Down(core.DeviceKeyboard, 9))
	}
	held := ws.StateHash()

	// The same tick without the press hashes differently.
	app2, ws2 := stepOnlyApp(t, newStore(entA))
	if err := ws2.RequestTicks(1); err != nil {
		t.Fatal(err)
	}
	stepApp(t, app2, 1)
	if ws2.StateHash() == held {
		t.Error("a held button is not in the state hash")
	}
	if h0 == held {
		t.Error("the hash did not change")
	}

	ws.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: 4, Source: core.SourceAgent})
	ws.Input().RestoreSnapshot(saved)
	if err := ws.SetTick(0); err != nil {
		t.Fatal(err)
	}
	if ws.InputSnapshot().Down(core.DeviceKeyboard, 4) || ws.StateHash() != h0 {
		t.Error("restoring the saved snapshot and tick did not give the saved state")
	}
	if err := ws.RequestTicks(1); err != nil {
		t.Fatal(err)
	}
	stepApp(t, app, 1)
	if ws.InputSnapshot().Released(core.DeviceKeyboard, 4) {
		t.Error("an event queued before the restore applied after it")
	}
}

func TestCheckpointRestoresPendingCommandsAndLocalTicks(t *testing.T) {
	st := newStore(entA)
	app, w := stepOnlyApp(t, st)
	if err := w.AddStateHashSource("store", func(h *core.StateHasher) { h.Value(st.fields[ref(entA, fHealth)]) }); err != nil {
		t.Fatal(err)
	}
	stepApp(t, app, 10)
	b := w.Commands()
	var ticks []uint64
	b.OnResult(func(r *core.BatchResult) {
		if r.Err != nil {
			t.Error(r.Err)
		}
		ticks = append(ticks, r.Tick)
	})
	submit := func(tick uint64, value float32) {
		t.Helper()
		if _, err := b.Submit(&core.Batch{Author: agent, Tick: tick, Commands: []core.Command{
			core.SetField(entA, bodyID, fHealth, core.Float32Value(value)),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	empty, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	submit(2, 17)
	submit(1, 13)
	withBatches, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(empty); err != nil {
		t.Fatal(err)
	}
	if b.Pending() != 0 {
		t.Fatalf("discarded timeline left %d batches", b.Pending())
	}
	var hashes [2]uint64
	for replay := range 2 {
		submit(3, 99)
		if err := w.RestoreResources(withBatches); err != nil {
			t.Fatal(err)
		}
		if err := w.SetTick(0); err != nil {
			t.Fatal(err)
		}
		if err := w.RequestTicks(2); err != nil {
			t.Fatal(err)
		}
		ticks = ticks[:0]
		for i, want := range []float32{13, 17} {
			stepApp(t, app, 1)
			if len(ticks) != i+1 || ticks[i] != uint64(i+1) || st.fields[ref(entA, fHealth)].Float32() != want {
				t.Fatalf("world tick %d, result ticks %v, state %v", w.Tick(), ticks, st.fields)
			}
			if replay == 0 {
				hashes[i] = w.StateHash()
			} else if w.StateHash() != hashes[i] {
				t.Fatalf("different state hash at tick %d after replay", w.Tick())
			}
		}
		if b.Pending() != 0 {
			t.Errorf("future submission was retained")
		}
	}
}
