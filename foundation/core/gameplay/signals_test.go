package gameplay_test

import (
	"bytes"
	"math"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Listeners before and after the senders must observe the same tick.
func TestSignalDeliveryAndRestore(t *testing.T) {
	_, st := app(t)
	listen := func(ch int) world.Entity {
		return add(t, st, []gameplay.Node{
			{Op: gameplay.Receive, Channel: ch, Next: 2},
			{Op: gameplay.Move, Value: 1},
		})
	}
	first := listen(32)
	senders := make([]world.Entity, 2)
	for i := range senders {
		senders[i] = add(t, st, []gameplay.Node{
			{Op: gameplay.Interact, Next: 2},
			{Op: gameplay.Send, Channel: 32, Next: 3},
			{Op: gameplay.Send, Channel: 1},
		})
		must(t, gameplay.Trigger(st, st.ID(senders[i])))
	}
	last, other, silent := listen(32), listen(1), listen(2)
	graph := func(e world.Entity) *gameplay.Graph {
		return st.Get(e, gameplay.GraphComponentID).(*gameplay.Graph)
	}
	x := func(e world.Entity) float32 {
		return st.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
	}
	r := &gameplay.Runner{Watch: st.ID(first)}
	must(t, r.Step(st, 1))
	if r.Sent != 0x80000001 || r.Visited != 1 || r.Passed != 0 {
		t.Fatalf("send tick: %+v", r)
	}
	if graph(first).Pending != 1<<31 || graph(last).Pending != 1<<31 || graph(other).Pending != 1 || graph(silent).Pending != 0 || x(first)+x(last)+x(other) != 0 {
		t.Fatal("incorrect routing or early delivery")
	}
	scene, err := world.MarshalScene(world.Capture(st, core.ScenePersist), st.Types())
	must(t, err)
	if bytes.Contains(scene, []byte("pending")) {
		t.Fatal("queued signals leaked into the authored scene")
	}
	snapshot := graph(first).AppendState(nil, core.SnapshotPersist)
	for _, e := range senders {
		must(t, st.Remove(e, gameplay.GraphComponentID))
	}
	*graph(first) = gameplay.Graph{}
	must(t, graph(first).DecodeState(snapshot, core.SnapshotPersist))
	r = &gameplay.Runner{Watch: st.ID(first)}
	for tick := uint64(2); tick <= 3; tick++ {
		must(t, r.Step(st, tick))
		if r.Sent != 0 || graph(first).Pending != 0 || x(first) != 1 || x(last) != 1 || x(other) != 1 || x(silent) != 0 {
			t.Fatalf("expected one delivery per listener, tick %d", tick)
		}
		if tick == 2 && (r.Passed != 3 || r.Visited != 3) {
			t.Fatal("missing receive trace")
		}
	}
}

func TestSignalFeedbackAndWorldIsolation(t *testing.T) {
	_, a := app(t)
	_, b := app(t)
	nodes := []gameplay.Node{
		{Op: gameplay.Interact, Next: 3, Else: 2},
		{Op: gameplay.Receive, Channel: 4, Next: 3},
		{Op: gameplay.Send, Channel: 4, Next: 4},
		{Op: gameplay.Move, Value: 1},
	}
	e, idle := add(t, a, nodes), add(t, b, nodes)
	must(t, gameplay.Trigger(a, a.ID(e)))
	var r gameplay.Runner
	var standalone gameplay.State
	tr := world.IdentityTransform()
	var tick uint64
	step := func() {
		tick++
		must(t, r.Step(a, tick))
		must(t, standalone.Step(nodes, tick, &tr, nil, tick == 1))
		if tr.Position[0] != float32(tick) || standalone.Signals != gameplay.Signal(4) || *a.Get(e, world.TransformComponentID).(*world.Transform) != tr {
			t.Fatalf("feedback failed on tick %d", tick)
		}
		must(t, r.Step(b, tick))
		if r.Sent != 0 || b.Get(idle, world.TransformComponentID).(*world.Transform).Position[0] != 0 {
			t.Fatal("signal crossed worlds")
		}
	}
	step()
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Fatalf("signal delivery allocated %g times per tick", n)
	}
}

func TestSignalFailureDoesNotPublish(t *testing.T) {
	_, st := app(t)
	dst := add(t, st, []gameplay.Node{{Op: gameplay.Receive, Channel: 1}})
	src := []gameplay.Node{{Op: gameplay.Send, Channel: 1}, {Op: gameplay.Light}}
	add(t, st, src)
	src[0].Next = 2
	add(t, st, src)
	r := gameplay.Runner{Traces: make(map[uuid.UUID]gameplay.Trace)}
	if r.Step(st, 1) == nil || len(r.Traces) != 0 || r.Sent != 0 || st.Get(dst, gameplay.GraphComponentID).(*gameplay.Graph).Pending != 0 {
		t.Fatal("failed tick delivered signals")
	}
	s := gameplay.State{Signals: gameplay.Signal(3)}
	before := s
	if s.Step(src, 1, nil, nil, false) == nil || s != before {
		t.Fatal("failed standalone step changed signals")
	}
}

func TestApproachStopsAndReverses(t *testing.T) {
	var s gameplay.State
	tr := world.IdentityTransform()
	nodes := []gameplay.Node{{Op: gameplay.Approach, Axis: 1, Speed: .375, Value: 1}}
	for i, want := range []float32{.375, .75, 1, 1, .625, .25, -.125, -.25, -.25} {
		if i == 4 {
			nodes[0].Value = -.25
		}
		must(t, s.Step(nodes, uint64(i+1), &tr, nil, false))
		if tr.Position[1] != want {
			t.Fatalf("step %d: got %g, want %g", i, tr.Position[1], want)
		}
	}
}

func TestSignalAndApproachValidation(t *testing.T) {
	for _, n := range []gameplay.Node{
		{Op: gameplay.Receive}, {Op: gameplay.Send, Channel: -1},
		{Op: gameplay.Send, Channel: gameplay.MaxChannels + 1},
		{Op: gameplay.Send, Channel: 1, Else: 2},
		{Op: gameplay.Toggle, Channel: 1}, {Op: gameplay.Move, Speed: 1},
		{Op: gameplay.Approach}, {Op: gameplay.Approach, Speed: -1},
		{Op: gameplay.Approach, Speed: float32(math.NaN())},
		{Op: gameplay.Approach, Speed: float32(math.Inf(1))},
	} {
		if _, err := gameplay.Encode([]gameplay.Node{n, {Op: gameplay.Start}}); err == nil {
			t.Fatalf("accepted %+v", n)
		}
	}
}

func TestTriggerSignalTargetsOneGraph(t *testing.T) {
	a, st := app(t)
	nodes := []gameplay.Node{
		{Op: gameplay.Receive, Channel: 2, Next: 2},
		{Op: gameplay.Receive, Channel: 3, Next: 3},
		{Op: gameplay.Toggle},
	}
	target, other := add(t, st, nodes), add(t, st, nodes)
	id := st.ID(target)
	for _, ch := range []int{2, 2, 3} {
		must(t, gameplay.TriggerSignal(st, id, ch))
	}
	if gameplay.TriggerSignal(st, id, 0) == nil || gameplay.TriggerSignal(st, id, 33) == nil {
		t.Fatal("accepted invalid signal")
	}
	if g := st.Get(target, gameplay.GraphComponentID).(*gameplay.Graph); g.Pulse || g.Pending != 6 {
		t.Fatalf("unexpected queue %+v", g)
	}
	for range 2 {
		must(t, (core.ManualDriver{}).Step(a))
		if !st.Get(target, gameplay.GraphComponentID).(*gameplay.Graph).Flag || st.Get(other, gameplay.GraphComponentID).(*gameplay.Graph).Flag {
			t.Fatal("target signal was missed, repeated, or broadcast")
		}
	}
}

func TestSignalTracesDistinguishListenersAndSenders(t *testing.T) {
	_, st := app(t)
	program := []gameplay.Node{{Op: gameplay.Interact, Next: 2}, {Op: gameplay.Send, Channel: 2}}
	sent, idle := add(t, st, program), add(t, st, program)
	receive := gameplay.Node{Op: gameplay.Receive, Channel: 2}
	active := add(t, st, []gameplay.Node{receive})
	skipped := add(t, st, []gameplay.Node{{Op: gameplay.Interact, Next: 2}, receive})
	r := gameplay.Runner{Traces: make(map[uuid.UUID]gameplay.Trace)}
	trace := func(e world.Entity) gameplay.Trace { return r.Traces[st.ID(e)] }
	must(t, gameplay.Trigger(st, st.ID(sent)))
	must(t, r.Step(st, 1))
	if len(r.Traces) != 4 || trace(sent).Sent != 2 || trace(idle).Sent != 0 || trace(active).Received != 0 || trace(skipped).Received != 0 {
		t.Fatal("wrong origin or early delivery", r.Traces)
	}
	must(t, r.Step(st, 2))
	if trace(active).Received != 2 || trace(skipped).Received != 0 || trace(sent).Sent != 0 || trace(active).Passed != 1 || trace(skipped).Visited != 1 {
		t.Fatal("queued and received were confused", r.Traces)
	}
	id := st.ID(active)
	must(t, st.Remove(active, gameplay.GraphComponentID))
	must(t, r.Step(st, 3))
	if _, ok := r.Traces[id]; ok || len(r.Traces) != 3 {
		t.Fatal("stale trace", r.Traces)
	}
}
