//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"net"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// scenario drives one workspace through batches, injected input and
// steps, and returns the state hash after every step.
func scenario(t *testing.T, keys []uint16) []string {
	return scenarioOn(t, newHarness(t, agentapi.Config{}), keys, func() {})
}

// scenarioOn is scenario on h; between runs after every injection, before
// the step that should apply it.
func scenarioOn(t *testing.T, h *harness, keys []uint16, between func()) []string {
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:run", Seed: 42}, nil)
	var hashes []string
	step := func(n int) {
		var r agent.SimResult
		c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:run", Ticks: n}, &r)
		hashes = append(hashes, r.StateHash)
		var now agent.SimResult
		c.ok(agent.MethodSimStateHash, agent.WorldParams{World: "ws:run"}, &now)
		if now.StateHash != r.StateHash || now.Tick != r.Tick {
			t.Errorf("sim.state_hash %s at %d differs from sim.step's %s at %d", now.StateHash, now.Tick, r.StateHash, r.Tick)
		}
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:run", Commands: room()}, nil)
	step(3)
	for i, k := range keys {
		c.ok(agent.MethodSimInjectInput, agent.InjectParams{World: "ws:run", Events: []agent.InputEvent{
			{Kind: "press", Device: "keyboard", Code: k},
			{Kind: "motion", Device: "mouse", X: float32(i) + 0.5},
		}}, nil)
		between()
		step(1)
		c.ok(agent.MethodSimInjectInput, agent.InjectParams{World: "ws:run", Events: []agent.InputEvent{
			{Kind: "release", Device: "keyboard", Code: k},
		}}, nil)
		between()
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:run", Commands: []agent.BatchCommand{
			{Op: agent.OpSet, Entity: id(6), Component: "test.transform", Field: "position", Value: raw([3]float32{float32(i), 2.5, 0})},
			{Op: agent.OpAdd, Entity: id(6), Component: "test.health", Values: map[string]json.RawMessage{"hp": raw(10 * i)}},
		}}, nil)
		step(7)
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:run", Commands: []agent.BatchCommand{
			{Op: agent.OpRemove, Entity: id(6), Component: "test.health"},
		}}, nil)
	}
	var r agent.SimResult
	c.ok(agent.MethodSimStateHash, agent.WorldParams{World: "ws:run"}, &r)
	hashes = append(hashes, r.StateHash) // after the last batch
	wantTick := uint64(3 + 8*len(keys))
	if r.Tick != wantTick {
		t.Errorf("tick = %d, want %d: the clock ran ticks nobody asked for", r.Tick, wantTick)
	}
	return hashes
}

// TestSimDeterminism: the same injected inputs and batches give the same
// state hashes, in two separate Apps; different input gives different
// hashes from the tick it is applied on.
func TestSimDeterminism(t *testing.T) {
	keys := []uint16{0x04, 0x1A, 0x16, 0x07}
	first := scenario(t, keys)
	second := scenario(t, keys)
	if len(first) != len(second) {
		t.Fatalf("%d and %d hashes", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("step %d: hash %s, then %s", i, first[i], second[i])
		}
	}
	for i := 1; i < len(first); i++ {
		if first[i] == first[i-1] {
			t.Errorf("steps %d and %d have the same hash: the hash does not see the simulation", i-1, i)
		}
	}
	other := scenario(t, []uint16{0x04, 0x1A, 0x16, 0x08}) // last key differs
	for i := range first {
		same := first[i] == other[i]
		if diverged := i >= len(first)-3; same == diverged {
			t.Errorf("step %d: same hash = %t; only the last key differs", i, same)
		}
	}
}

// TestSimDeterminismFreeClock: with the App's clock running free, as in
// the live editor, and a human pressing keys on the App's input
// throughout, the workspace gives the same hashes as with the clock
// paused: injected input lands on the workspace's own steps, never on a
// free tick, and the human's never reaches it. The human's input still
// applies to the App.
func TestSimDeterminismFreeClock(t *testing.T) {
	keys := []uint16{0x04, 0x1A, 0x16, 0x07}
	paused := scenario(t, keys)
	h := newFreeHarness(t, agentapi.Config{})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { // the human
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			kind := core.InputPress
			if i%2 == 1 {
				kind = core.InputRelease
			}
			h.app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: 0x2C, Source: core.SourceHardware})
		}
	}()
	// Free ticks pass between each injection and the step meant to
	// apply it.
	free := scenarioOn(t, h, keys, func() { time.Sleep(40 * time.Millisecond) })
	close(stop)
	<-done
	if len(free) != len(paused) {
		t.Fatalf("%d and %d hashes", len(free), len(paused))
	}
	for i := range paused {
		if free[i] != paused[i] {
			t.Fatalf("step %d: hash %s with the clock running free, %s paused", i, free[i], paused[i])
		}
	}
	var appTick uint64
	var accepted core.SourceMask
	onApp(t, h, func() { appTick, accepted = h.app.Clock().Tick(), h.app.Input().Accepted() })
	if want := uint64(3 + 8*len(keys)); appTick < want+uint64(2*len(keys)) {
		t.Errorf("the App ran %d ticks; the test needs free ticks beyond the workspace's %d", appTick, want)
	}
	if !accepted.Has(core.SourceHardware) {
		t.Error("injecting into the workspace masked the human's input")
	}
}

func TestInjectInputValidation(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:a"}, nil)
	e := c.fail(agent.MethodSimInjectInput, agent.InjectParams{World: "ws:a", Events: []agent.InputEvent{
		{Kind: "press", Code: 300},
		{Kind: "axis", Device: "keyboard", Code: 1},
		{Kind: "wiggle"},
		{Kind: "press", Pad: 1},
		{Kind: "press", Device: "gamepad", Pad: 9},
	}}, core.CodeInvalid)
	if len(e.Data.Details) != 5 {
		t.Errorf("details = %q", e.Data.Details)
	}
	c.ok(agent.MethodSimInjectInput, agent.InjectParams{World: "ws:a", Events: []agent.InputEvent{
		{Kind: "connect", Pad: 2, X: 1}, {Kind: "press", Device: "gamepad", Pad: 2}, {Kind: "press", Device: "touch", Code: 9}, {Kind: "touch", Code: 9, X: 4}, {Kind: "touch_cancel", Code: 9}, {Kind: "disconnect", Pad: 2},
	}}, nil)
	c.fail(agent.MethodSimStep, agent.StepParams{World: "ws:a"}, core.CodeInvalid)
	c.fail(agent.MethodSimStep, agent.StepParams{World: "ws:nope", Ticks: 1}, core.CodeNotFound)
}

func TestQuotas(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	h := newHarness(t, agentapi.Config{
		Now: func() time.Time { return now }, // frozen: buckets never refill
		Limits: agent.Limits{
			MaxBatchCommands: 8,
			MaxStepTicks:     50,
			MaxCaptureWidth:  64, MaxCaptureHeight: 64,
			MaxInjectEvents: 2,
			MaxTreePage:     2,
			Commands:        agent.Rate{PerSecond: 1, Burst: 6},
			Entities:        agent.Rate{PerSecond: 1, Burst: 4},
			Ticks:           agent.Rate{PerSecond: 10, Burst: 60},
			Calls:           agent.Rate{PerSecond: 1, Burst: 40},
		},
	})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:q"}, nil)

	// Hard limits: refused at once, with no wait (reduce the request).
	e := c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "ws:q", Commands: make([]agent.BatchCommand, 9)}, core.CodeQuota)
	if e.Data.RetryAfterMS != 0 {
		t.Errorf("over a hard limit, retry_after_ms = %d", e.Data.RetryAfterMS)
	}
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "ws:q", Commands: room()[:5]}, core.CodeQuota) // 5 entities > burst 4
	c.fail(agent.MethodSimStep, agent.StepParams{World: "ws:q", Ticks: 51}, core.CodeQuota)
	c.fail(agent.MethodViewportDescribe, agent.ViewportParams{World: "ws:q", Width: 65}, core.CodeQuota)
	c.fail(agent.MethodSimInjectInput, agent.InjectParams{World: "ws:q", Events: make([]agent.InputEvent, 3)}, core.CodeQuota)

	// Rates: the bucket empties and the agent is told how long to wait.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:q", Commands: room()[:4]}, nil)
	e = c.fail(agent.MethodCmdBatch, agent.BatchParams{World: "ws:q", Commands: room()[4:6]}, core.CodeQuota)
	if e.Data.RetryAfterMS < 1000 {
		t.Errorf("commands bucket: retry_after_ms = %d, want about 2000", e.Data.RetryAfterMS)
	}
	c.ok(agent.MethodSimStep, agent.StepParams{World: "ws:q", Ticks: 50}, nil)
	e = c.fail(agent.MethodSimStep, agent.StepParams{World: "ws:q", Ticks: 20}, core.CodeQuota)
	if e.Data.RetryAfterMS != 1000 {
		t.Errorf("ticks bucket: retry_after_ms = %d, want 1000", e.Data.RetryAfterMS)
	}
	var page agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "ws:q", Limit: 100}, &page)
	if len(page.Entities) != 2 || !page.Truncated || page.NextCursor == "" {
		t.Errorf("tree page: %d entities, truncated %t", len(page.Entities), page.Truncated)
	}

	// The circuit breaker: the same failing call, again and again.
	bad := agent.TreeParams{World: "ws:q", IDs: []uuid.UUID{id(77)}}
	for range 5 {
		c.fail(agent.MethodWorldTree, bad, core.CodeNotFound)
	}
	e = c.fail(agent.MethodWorldTree, bad, core.CodeQuota)
	if e.Data.RetryAfterMS <= 0 {
		t.Errorf("breaker: retry_after_ms = %d", e.Data.RetryAfterMS)
	}
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "ws:q"}, nil) // a different call passes

	// Calls: the per-session call bucket runs dry too.
	for {
		resp := c.call(agent.MethodWorldList, struct{}{})
		if resp.Error != nil {
			if resp.Error.Data.Code != core.CodeQuota || resp.Error.Data.RetryAfterMS <= 0 {
				t.Fatalf("call bucket: %+v", resp.Error.Data)
			}
			break
		}
	}
}

func TestRequestTooLarge(t *testing.T) {
	// A socket, not a pipe: the kernel buffers the bytes the server
	// refuses to read.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback TCP:", err)
	}
	h := newHarness(t, agentapi.Config{Listener: l, Limits: agent.Limits{MaxRequestBytes: 1024}})
	c := h.dial(l.Addr())
	big := make([]byte, 2048)
	for i := range big {
		big[i] = 'x'
	}
	resp := c.raw(append(append([]byte(`{"jsonrpc":"2.0","id":1,"method":"help.guide","params":{"x":"`), big...), "\"}}\n"...))
	if resp.Error == nil || resp.Error.Data.Code != core.CodeQuota {
		t.Fatalf("oversized request: %+v", resp.Error)
	}
}
