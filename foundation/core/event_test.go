package core_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// damageEvent and stepEvent are plain-value events, as the bus requires.
type damageEvent struct {
	target uint64
	damage int32
}

type stepEvent struct {
	entity uint64
}

// TestEventBusVisibility proves the timing rule of blueprint §3 and §15.4:
// the bus swaps at the start of each tick, so an event emitted during tick T
// is invisible in T, visible throughout T+1, and gone in T+2.
func TestEventBusVisibility(t *testing.T) {
	bus := core.NewEventBus()

	// Tick 1.
	bus.Swap()
	bus.Emit(damageEvent{target: 1, damage: 10})
	if got := bus.Read[damageEvent](); len(got) != 0 {
		t.Fatalf("tick 1: emitted event visible in its own tick: %v", got)
	}
	if got := bus.Queued[damageEvent](); !slices.Equal(got, []damageEvent{{1, 10}}) {
		t.Fatalf("tick 1: Queued = %v, want the emitted event", got)
	}

	// Tick 2: the event is visible to every reader, for the whole tick, even
	// while new events are emitted.
	bus.Swap()
	want := []damageEvent{{1, 10}}
	if got := bus.Read[damageEvent](); !slices.Equal(got, want) {
		t.Fatalf("tick 2: Read = %v, want %v", got, want)
	}
	bus.Emit(damageEvent{target: 2, damage: 20})
	if got := bus.Read[damageEvent](); !slices.Equal(got, want) {
		t.Fatalf("tick 2, second reader after an emit: Read = %v, want %v", got, want)
	}

	// Tick 3: tick 1's event is gone, tick 2's is visible.
	bus.Swap()
	want = []damageEvent{{2, 20}}
	if got := bus.Read[damageEvent](); !slices.Equal(got, want) {
		t.Fatalf("tick 3: Read = %v, want %v", got, want)
	}

	// Tick 4: nothing was emitted in tick 3. The unread-or-not event of
	// tick 2 does not linger.
	bus.Swap()
	if got := bus.Read[damageEvent](); len(got) != 0 {
		t.Fatalf("tick 4: Read = %v, want none", got)
	}
	if got := bus.Queued[damageEvent](); len(got) != 0 {
		t.Fatalf("tick 4: Queued = %v, want none", got)
	}
}

// TestEventBusUnreadEventsExpire proves an event nobody reads lives exactly
// one tick like any other.
func TestEventBusUnreadEventsExpire(t *testing.T) {
	bus := core.NewEventBus()
	bus.Emit(stepEvent{entity: 7})
	bus.Swap() // visible now, and nobody reads it
	bus.Swap()
	if got := bus.Read[stepEvent](); len(got) != 0 {
		t.Fatalf("unread event survived its tick: %v", got)
	}
}

// TestEventBusEmittedBeforeFirstSwap covers events emitted outside a tick
// (for example from PreUpdate): they are delivered to the next tick.
func TestEventBusEmittedBeforeFirstSwap(t *testing.T) {
	var bus core.EventBus // the zero bus is usable
	bus.Emit(damageEvent{target: 3})
	if got := bus.Read[damageEvent](); len(got) != 0 {
		t.Fatalf("event visible before any swap: %v", got)
	}
	bus.Swap()
	if got := bus.Read[damageEvent](); !slices.Equal(got, []damageEvent{{target: 3}}) {
		t.Fatalf("Read = %v, want the event emitted before the tick", got)
	}
}

// TestEventBusOrder proves events are read in the order they were written,
// across buffer growth, and that event types do not disturb each other.
func TestEventBusOrder(t *testing.T) {
	bus := core.NewEventBus()
	const n = 5000 // far past any initial buffer size, so the buffer grows
	for tick := range 3 {
		for i := range n {
			if !bus.Emit(damageEvent{target: uint64(tick), damage: int32(i)}) {
				t.Fatalf("tick %d: Emit %d refused", tick, i)
			}
			if i%3 == 0 {
				bus.Emit(stepEvent{entity: uint64(i)})
			}
		}
		bus.Swap()

		hits := bus.Read[damageEvent]()
		if len(hits) != n {
			t.Fatalf("tick %d: read %d hits, want %d", tick, len(hits), n)
		}
		for i, h := range hits {
			if h.target != uint64(tick) || h.damage != int32(i) {
				t.Fatalf("tick %d: hits[%d] = %+v, out of order", tick, i, h)
			}
		}
		steps := bus.Read[stepEvent]()
		if len(steps) != (n+2)/3 {
			t.Fatalf("tick %d: read %d footsteps, want %d", tick, len(steps), (n+2)/3)
		}
		for i, s := range steps {
			if s.entity != uint64(i*3) {
				t.Fatalf("tick %d: footsteps[%d] = %+v, out of order", tick, i, s)
			}
		}
	}
}

// TestEventBusLimit proves the overflow policy: at the limit the newest event
// is dropped and counted, the queued events are untouched, and the next tick
// starts with the full limit again.
func TestEventBusLimit(t *testing.T) {
	bus := core.NewEventBus()
	q, err := bus.Register[damageEvent](core.EventOptions{Reserve: 2, Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if q.Limit() != 3 {
		t.Fatalf("Limit = %d, want 3", q.Limit())
	}

	for i := range 3 {
		if !q.Emit(damageEvent{damage: int32(i)}) {
			t.Fatalf("Emit %d refused below the limit", i)
		}
	}
	for i := 3; i < 5; i++ {
		if bus.Emit(damageEvent{damage: int32(i)}) {
			t.Fatalf("Emit %d accepted past the limit", i)
		}
	}
	if q.Dropped() != 2 || bus.Dropped() != 2 {
		t.Fatalf("Dropped = %d (queue), %d (bus), want 2", q.Dropped(), bus.Dropped())
	}

	bus.Swap()
	want := []damageEvent{{damage: 0}, {damage: 1}, {damage: 2}}
	if got := q.Read(); !slices.Equal(got, want) {
		t.Fatalf("Read = %v, want the first three in order: %v", got, want)
	}

	// The limit is per tick: the write buffer is empty again after the swap,
	// while the three visible events are still being read.
	for i := range 3 {
		if !q.Emit(damageEvent{damage: int32(10 + i)}) {
			t.Fatalf("next tick: Emit %d refused", i)
		}
	}
	if q.Emit(damageEvent{damage: 99}) {
		t.Fatal("next tick: Emit accepted past the limit")
	}
	if got := q.Read(); !slices.Equal(got, want) {
		t.Fatalf("visible events changed while the next tick filled up: %v", got)
	}
	if q.Dropped() != 3 {
		t.Fatalf("Dropped = %d, want 3 (the count is cumulative)", q.Dropped())
	}

	// Another type on the same bus has its own, default, limit.
	if !bus.Emit(stepEvent{}) {
		t.Fatal("a full queue of one type refused an event of another type")
	}
	if got := bus.Queue[stepEvent]().Limit(); got != core.DefaultEventLimit {
		t.Fatalf("default limit = %d, want %d", got, core.DefaultEventLimit)
	}
}

// TestEventBusDefaultLimit fills a queue to the default limit.
func TestEventBusDefaultLimit(t *testing.T) {
	bus := core.NewEventBus()
	q := bus.Queue[stepEvent]()
	for i := range core.DefaultEventLimit {
		if !q.Emit(stepEvent{entity: uint64(i)}) {
			t.Fatalf("Emit %d refused below the default limit", i)
		}
	}
	if q.Emit(stepEvent{}) {
		t.Fatal("Emit accepted past the default limit")
	}
	bus.Swap()
	got := q.Read()
	if len(got) != core.DefaultEventLimit || got[len(got)-1].entity != core.DefaultEventLimit-1 {
		t.Fatalf("read %d events, want %d ending in the last accepted one", len(got), core.DefaultEventLimit)
	}
}

func TestEventBusRegister(t *testing.T) {
	t.Run("invalid options", func(t *testing.T) {
		for _, opts := range []core.EventOptions{
			{Reserve: -1},
			{Limit: -1},
			{Reserve: 5, Limit: 4},
			{Reserve: core.DefaultEventLimit + 1},
		} {
			bus := core.NewEventBus()
			if _, err := bus.Register[damageEvent](opts); !errors.Is(err, core.ErrEventOptions) {
				t.Errorf("Register(%+v) = %v, want ErrEventOptions", opts, err)
			}
			// A failed registration leaves the type unregistered.
			if _, err := bus.Register[damageEvent](core.EventOptions{}); err != nil {
				t.Errorf("Register after a failed Register(%+v): %v", opts, err)
			}
		}
	})
	t.Run("twice", func(t *testing.T) {
		bus := core.NewEventBus()
		if _, err := bus.Register[damageEvent](core.EventOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := bus.Register[damageEvent](core.EventOptions{}); !errors.Is(err, core.ErrEventRegistered) {
			t.Fatalf("second Register = %v, want ErrEventRegistered", err)
		}
		if _, err := bus.Register[stepEvent](core.EventOptions{}); err != nil {
			t.Fatalf("registering a different type: %v", err)
		}
	})
	t.Run("after first use", func(t *testing.T) {
		bus := core.NewEventBus()
		bus.Emit(damageEvent{})
		if _, err := bus.Register[damageEvent](core.EventOptions{Limit: 8}); !errors.Is(err, core.ErrEventRegistered) {
			t.Fatalf("Register after Emit = %v, want ErrEventRegistered", err)
		}
	})
	t.Run("queue identity", func(t *testing.T) {
		bus := core.NewEventBus()
		q, err := bus.Register[damageEvent](core.EventOptions{Limit: 8})
		if err != nil {
			t.Fatal(err)
		}
		if bus.Queue[damageEvent]() != q {
			t.Fatal("Queue returned a different queue than Register")
		}
		q.Emit(damageEvent{damage: 4})
		bus.Swap()
		if got := bus.Read[damageEvent](); !slices.Equal(got, []damageEvent{{damage: 4}}) {
			t.Fatalf("bus.Read = %v, want the event emitted through the queue", got)
		}
	})
	t.Run("reserve", func(t *testing.T) {
		// Within the reserve, not even the first ticks allocate.
		bus := core.NewEventBus()
		q, err := bus.Register[damageEvent](core.EventOptions{Reserve: 64})
		if err != nil {
			t.Fatal(err)
		}
		allocs := testing.AllocsPerRun(10, func() {
			for i := range 64 {
				q.Emit(damageEvent{damage: int32(i)})
			}
			bus.Swap()
		})
		if allocs != 0 {
			t.Fatalf("emitting within the reserve allocated %v times per tick, want 0", allocs)
		}
	})
}

// TestEventBusUnknownType proves reading a type nobody emitted is empty and
// creates nothing.
func TestEventBusUnknownType(t *testing.T) {
	bus := core.NewEventBus()
	if got := bus.Read[damageEvent](); got != nil {
		t.Fatalf("Read of an unknown type = %v, want nil", got)
	}
	if got := bus.Queued[damageEvent](); got != nil {
		t.Fatalf("Queued of an unknown type = %v, want nil", got)
	}
	// Still unregistered: Register succeeds.
	if _, err := bus.Register[damageEvent](core.EventOptions{}); err != nil {
		t.Fatalf("Read or Queued created a queue: %v", err)
	}
	bus.Swap()
	bus.Clear()
	if bus.Dropped() != 0 {
		t.Fatalf("Dropped = %d on an unused bus", bus.Dropped())
	}
}

// TestEventBusQueuedRestores proves Queued is enough to save and restore the
// bus at a tick boundary: re-emitting the queued events in order on another
// bus gives the same next tick.
func TestEventBusQueuedRestores(t *testing.T) {
	bus := core.NewEventBus()
	bus.Emit(damageEvent{damage: 1}) // visible during the tick below, dead after it
	bus.Swap()
	bus.Emit(damageEvent{damage: 2})
	bus.Emit(stepEvent{entity: 9})
	bus.Emit(damageEvent{damage: 3})

	// Tick boundary: save.
	savedHits := slices.Clone(bus.Queued[damageEvent]())
	savedSteps := slices.Clone(bus.Queued[stepEvent]())

	restored := core.NewEventBus()
	for _, ev := range savedHits {
		restored.Emit(ev)
	}
	for _, ev := range savedSteps {
		restored.Emit(ev)
	}

	bus.Swap()
	restored.Swap()
	if a, b := bus.Read[damageEvent](), restored.Read[damageEvent](); !slices.Equal(a, b) || len(a) != 2 {
		t.Fatalf("hits differ after restore: %v vs %v", a, b)
	}
	if a, b := bus.Read[stepEvent](), restored.Read[stepEvent](); !slices.Equal(a, b) || len(a) != 1 {
		t.Fatalf("footsteps differ after restore: %v vs %v", a, b)
	}
}

func TestEventBusClear(t *testing.T) {
	bus := core.NewEventBus()
	q, err := bus.Register[damageEvent](core.EventOptions{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	q.Emit(damageEvent{damage: 1})
	bus.Swap()
	q.Emit(damageEvent{damage: 2})
	q.Emit(damageEvent{damage: 3}) // dropped

	bus.Clear()
	if len(q.Read()) != 0 || len(q.Queued()) != 0 {
		t.Fatalf("after Clear: Read = %v, Queued = %v, want both empty", q.Read(), q.Queued())
	}
	if q.Dropped() != 1 || q.Limit() != 1 {
		t.Fatalf("Clear changed the drop count or limit: %d, %d", q.Dropped(), q.Limit())
	}
	if !q.Emit(damageEvent{damage: 4}) {
		t.Fatal("Emit refused after Clear")
	}
	bus.Swap()
	if got := q.Read(); !slices.Equal(got, []damageEvent{{damage: 4}}) {
		t.Fatalf("Read after Clear and a tick = %v", got)
	}
}

// TestEventBusReadIsAView proves Read hands out the buffer itself (no copy)
// and that appending to the result cannot overwrite the queue's storage.
func TestEventBusReadIsAView(t *testing.T) {
	bus := core.NewEventBus()
	q, err := bus.Register[damageEvent](core.EventOptions{Reserve: 8})
	if err != nil {
		t.Fatal(err)
	}
	q.Emit(damageEvent{damage: 1})
	q.Emit(damageEvent{damage: 2})
	bus.Swap()

	a, b := q.Read(), bus.Read[damageEvent]()
	if &a[0] != &b[0] {
		t.Fatal("two reads returned different storage: Read copies")
	}
	if cap(a) != len(a) {
		t.Fatalf("Read returned cap %d for len %d; an append could write into the queue", cap(a), len(a))
	}
	// Events are processed in place through a pointer, without copying.
	total := int32(0)
	for i := range a {
		total += (&a[i]).damage
	}
	if total != 3 {
		t.Fatalf("total damage = %d, want 3", total)
	}
}

// warmEventBus returns a bus with two event types, each warmed up so that both of
// its buffers hold perTick events without growing, and their queues.
func warmEventBus(perTick int) (*core.EventBus, *core.EventQueue[damageEvent], *core.EventQueue[stepEvent]) {
	bus := core.NewEventBus()
	hits, steps := bus.Queue[damageEvent](), bus.Queue[stepEvent]()
	for range 2 { // two ticks: one per buffer
		for i := range perTick {
			hits.Emit(damageEvent{damage: int32(i)})
			steps.Emit(stepEvent{entity: uint64(i)})
		}
		bus.Swap()
	}
	return bus, hits, steps
}

// TestEventBusSwapAllocs is the M0 exit gate "0 allocs/op on event-bus swap"
// (blueprint §13). It measures the swap alone and a whole tick of emitting,
// swapping and reading.
func TestEventBusSwapAllocs(t *testing.T) {
	const perTick = 1000

	t.Run("swap", func(t *testing.T) {
		bus, _, _ := warmEventBus(perTick)
		if allocs := testing.AllocsPerRun(1000, bus.Swap); allocs != 0 {
			t.Fatalf("Swap allocated %v times per run, want 0", allocs)
		}
	})

	t.Run("tick through queues", func(t *testing.T) {
		bus, hits, steps := warmEventBus(perTick)
		var sink int64
		allocs := testing.AllocsPerRun(100, func() {
			bus.Swap()
			for i := range perTick {
				hits.Emit(damageEvent{damage: int32(i)})
				steps.Emit(stepEvent{entity: uint64(i)})
			}
			for _, h := range hits.Read() {
				sink += int64(h.damage)
			}
			for _, s := range steps.Read() {
				sink += int64(s.entity)
			}
		})
		if allocs != 0 {
			t.Fatalf("a warmed-up tick allocated %v times, want 0", allocs)
		}
		if sink == 0 {
			t.Fatal("the tick read nothing")
		}
	})

	t.Run("tick through the bus", func(t *testing.T) {
		// The generic bus methods look the queue up by type; that must not
		// allocate either.
		bus, _, _ := warmEventBus(perTick)
		var sink int64
		allocs := testing.AllocsPerRun(100, func() {
			bus.Swap()
			for i := range perTick {
				bus.Emit(damageEvent{damage: int32(i)})
				bus.Emit(stepEvent{entity: uint64(i)})
			}
			for _, h := range bus.Read[damageEvent]() {
				sink += int64(h.damage)
			}
			for _, s := range bus.Queued[stepEvent]() {
				sink += int64(s.entity)
			}
			sink += int64(bus.Dropped())
		})
		if allocs != 0 {
			t.Fatalf("a warmed-up tick through the bus allocated %v times, want 0", allocs)
		}
		if sink == 0 {
			t.Fatal("the tick read nothing")
		}
	})

	t.Run("at the limit", func(t *testing.T) {
		// Dropping must not allocate: a flood costs nothing but the counter.
		bus := core.NewEventBus()
		q, err := bus.Register[damageEvent](core.EventOptions{Reserve: 4, Limit: 4})
		if err != nil {
			t.Fatal(err)
		}
		allocs := testing.AllocsPerRun(100, func() {
			for range 16 {
				q.Emit(damageEvent{})
			}
			bus.Swap()
		})
		if allocs != 0 {
			t.Fatalf("emitting past the limit allocated %v times per tick, want 0", allocs)
		}
	})
}

// BenchmarkEventBusSwap measures the tick-boundary swap with 66 event types
// on the bus, two of them warmed up to 1000 events.
func BenchmarkEventBusSwap(b *testing.B) {
	bus, _, _ := warmEventBus(1000)
	registerManyEventTypes(bus)
	b.ReportAllocs()
	for b.Loop() {
		bus.Swap()
	}
}

// BenchmarkEventBusTick measures a whole tick: swap, 1000 events emitted and
// 1000 read, through a queue held by the caller.
func BenchmarkEventBusTick(b *testing.B) {
	bus, hits, _ := warmEventBus(1000)
	var sink int64
	b.ReportAllocs()
	for b.Loop() {
		bus.Swap()
		for i := range 1000 {
			hits.Emit(damageEvent{damage: int32(i)})
		}
		for _, h := range hits.Read() {
			sink += int64(h.damage)
		}
	}
	_ = sink
}

// BenchmarkEventBusEmit compares emitting through the bus (one map lookup
// per event) with emitting through a held queue.
func BenchmarkEventBusEmit(b *testing.B) {
	b.Run("bus", func(b *testing.B) {
		bus, _, _ := warmEventBus(1000)
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			if i++; i == 1000 {
				i = 0
				bus.Swap()
			}
			bus.Emit(damageEvent{damage: 1})
		}
	})
	b.Run("queue", func(b *testing.B) {
		bus, hits, _ := warmEventBus(1000)
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			if i++; i == 1000 {
				i = 0
				bus.Swap()
			}
			hits.Emit(damageEvent{damage: 1})
		}
	})
}

// pairEvent gives one distinct event type per pair of type arguments.
type pairEvent[A, B any] struct{}

// registerManyEventTypes adds 64 event types to bus.
func registerManyEventTypes(bus *core.EventBus) {
	registerEight[int8](bus)
	registerEight[int16](bus)
	registerEight[int32](bus)
	registerEight[int64](bus)
	registerEight[uint8](bus)
	registerEight[uint16](bus)
	registerEight[uint32](bus)
	registerEight[uint64](bus)
}

func registerEight[A any](bus *core.EventBus) {
	bus.Queue[pairEvent[A, int8]]()
	bus.Queue[pairEvent[A, int16]]()
	bus.Queue[pairEvent[A, int32]]()
	bus.Queue[pairEvent[A, int64]]()
	bus.Queue[pairEvent[A, uint8]]()
	bus.Queue[pairEvent[A, uint16]]()
	bus.Queue[pairEvent[A, uint32]]()
	bus.Queue[pairEvent[A, uint64]]()
}

// ExampleEventBus shows one event crossing a tick boundary.
func ExampleEventBus() {
	bus := core.NewEventBus()

	// Tick 1: a system emits.
	bus.Swap()
	bus.Emit(damageEvent{target: 42, damage: 5})
	fmt.Println("tick 1 sees", len(bus.Read[damageEvent]()), "hits")

	// Tick 2: every system can read it.
	bus.Swap()
	for _, h := range bus.Read[damageEvent]() {
		fmt.Println("tick 2 sees a hit on", h.target, "for", h.damage)
	}

	// Tick 3: it is gone.
	bus.Swap()
	fmt.Println("tick 3 sees", len(bus.Read[damageEvent]()), "hits")

	// Output:
	// tick 1 sees 0 hits
	// tick 2 sees a hit on 42 for 5
	// tick 3 sees 0 hits
}

func TestEventCheckpoint(t *testing.T) {
	type early struct{ n int }
	type late struct{ n int }
	b := core.NewEventBus()
	b.Emit(early{1})
	b.Swap()
	b.Emit(early{2})
	b.Emit(early{3})
	restore := b.Checkpoint()
	for range 2 {
		b.Swap()
		b.Emit(early{4})
		b.Emit(late{5}) // a type that had no queue yet
		restore()
		if got := b.Read[early](); !slices.Equal(got, []early{{1}}) {
			t.Errorf("visible: %v", got)
		}
		if got := b.Queued[early](); !slices.Equal(got, []early{{2}, {3}}) {
			t.Errorf("queued: %v", got)
		}
		if got := b.Queued[late](); len(got) != 0 {
			t.Errorf("an event from the dropped future stayed: %v", got)
		}
	}
	b.Clear()
	if n := testing.AllocsPerRun(10, func() { b.Checkpoint() }); n > 1 {
		t.Errorf("%v allocations without events", n)
	}
}
