package core

import (
	"fmt"
	"slices"
)

// DefaultEventLimit is the number of events of one type an [EventBus]
// accepts between two swaps when the type was registered without an explicit
// limit.
const DefaultEventLimit = 1 << 16

// Sentinel errors returned (wrapped) by [EventBus.Register].
const (
	// ErrEventRegistered reports an event type registered twice, or
	// registered after its queue was already created by first use.
	ErrEventRegistered Error = "core: event type is already registered"
	// ErrEventOptions reports [EventOptions] with a negative field or a
	// reserve larger than the limit.
	ErrEventOptions Error = "core: invalid event options"
)

// EventOptions sizes the queue of one event type.
type EventOptions struct {
	// Reserve is the number of events each of the queue's two buffers can
	// hold before it has to grow. Buffers are allocated at registration, so a
	// type that never exceeds its reserve never allocates afterwards. Zero
	// allocates nothing until the first event.
	Reserve int
	// Limit is the most events of the type accepted between two swaps.
	// Events emitted past it are dropped and counted (see
	// [EventQueue.Emit]). Zero means [DefaultEventLimit].
	Limit int
}

// EventQueue holds the events of one type E on an [EventBus]. Systems that
// emit or read on a hot path fetch their queue once with [EventBus.Queue]
// and keep it: the queue's methods do no map lookup.
//
// A queue has two buffers. Emit appends to the write buffer; Read returns
// the read buffer. The bus's Swap exchanges them, which is the only moment
// events change visibility. See [EventBus] for the timing rules.
//
// Queues are created by a bus and are not synchronized (see [EventBus]).
type EventQueue[E any] struct {
	read    []E // visible to readers until the next swap
	write   []E // emitted since the last swap, visible after the next one
	limit   int
	dropped uint64
}

// Emit queues ev. It becomes visible to [EventQueue.Read] after the bus's
// next Swap and stays visible until the Swap after that.
//
// Emit reports false, and counts the event in [EventQueue.Dropped], when the
// queue already holds its limit of events for this tick: the newest event is
// the one dropped, so the events already queued keep their order and
// position. The limit is configuration, not timing, so the same run drops
// the same events in every binary.
//
// Emit allocates only when the write buffer grows past the largest size it
// has reached before.
func (q *EventQueue[E]) Emit(ev E) bool {
	if len(q.write) >= q.limit {
		q.dropped++
		return false
	}
	q.write = append(q.write, ev)
	return true
}

// Read returns the events visible now: those emitted between the previous
// two swaps, in the order they were emitted. Every reader sees all of them;
// reading consumes nothing.
//
// The slice is the queue's own buffer, not a copy. Treat it as read-only and
// do not keep it past the next Swap, which reuses the storage.
func (q *EventQueue[E]) Read() []E {
	return q.read[:len(q.read):len(q.read)]
}

// Queued returns the events emitted since the last swap, in emission order.
// They are not yet visible to Read. This is the simulation state a save or a
// state hash must cover at a tick boundary: re-emitting them in order on a
// cleared bus restores it.
//
// The slice aliases the queue's buffer under the same rules as
// [EventQueue.Read].
func (q *EventQueue[E]) Queued() []E {
	return q.write[:len(q.write):len(q.write)]
}

// Limit returns the most events the queue accepts between two swaps.
func (q *EventQueue[E]) Limit() int { return q.limit }

// Dropped returns how many events Emit has refused since the queue was
// created.
func (q *EventQueue[E]) Dropped() uint64 { return q.dropped }

// swap makes the queued events visible and recycles the buffer of the
// events that were visible. The recycled buffer is not zeroed: events are
// plain values (see EventBus), so there is nothing for the collector to
// release.
func (q *EventQueue[E]) swap() {
	q.read, q.write = q.write, q.read[:0]
}

// clear discards visible and queued events and keeps both buffers.
func (q *EventQueue[E]) clear() {
	q.read, q.write = q.read[:0], q.write[:0]
}

// save copies the visible and the queued events. It returns nil if there are
// none.
func (q *EventQueue[E]) save() func() {
	if len(q.read)+len(q.write) == 0 {
		return nil
	}
	read, write := slices.Clone(q.read), slices.Clone(q.write)
	return func() { q.read, q.write = append(q.read[:0], read...), append(q.write[:0], write...) }
}

// eventBuffer is what the bus needs from a queue of any event type.
type eventBuffer interface {
	swap()
	clear()
	save() (restore func())
	Limit() int
	Dropped() uint64
}

// eventKey[E] is the bus's map key for event type E, on the same principle
// as resourceKey: the type is the key and no reflection is needed.
type eventKey[E any] struct{}

// EventBus delivers typed events from the code that emits them to the code
// that reads them one step later. It is double-buffered per event type:
//
//   - Emit appends to the type's write buffer.
//   - Swap makes everything emitted since the previous Swap visible, and
//     discards what was visible before.
//   - Read returns the visible events, in emission order.
//
// The simulation bus is swapped once at the start of every fixed tick,
// before any system runs (blueprint §3, frame stages; §15.4, "Events are
// visible next tick"). An event emitted during tick T, or between ticks, is
// therefore visible during the whole of tick T+1, to every system regardless
// of its place in the order, and gone when tick T+2 starts. No system sees
// an event in the tick that emitted it. Events are delivered per tick and
// never per frame, so the result does not depend on how ticks group into
// frames. An event nobody reads is discarded like any other when its tick
// ends.
//
// Order is deterministic: Read yields events of one type in exactly the
// order Emit was called. With systems run in their canonical order that is
// the same on every run. There is no order between events of different
// types; put values that must stay ordered in one type.
//
// Events are plain values: flat structs holding handles or IDs, not
// pointers, strings or slices. Buffers are reused without being zeroed, so a
// pointer in an event would stay reachable until overwritten.
//
// An EventBus is not synchronized. In Stage A one goroutine runs the tick
// and uses the bus. The App's bus serves the play worlds that tick with it
// ([App.Events]); a step-only world has a bus of its own ([World.Events]). A
// bus that is swapped at some other time (editor progress events, once per
// frame) can be stored as a resource with [App.SetResource].
//
// The zero EventBus is empty and ready to use.
//
//god3:world
type EventBus struct {
	queues map[any]eventBuffer // eventKey[E] -> *EventQueue[E]
	order  []eventBuffer       // every queue once, for Swap; order is not observable
	limits *EventBus           // where a queue made by first use takes its limit from; may be nil
}

// NewEventBus returns an empty bus.
func NewEventBus() *EventBus { return new(EventBus) }

// Register creates the queue for event type E with explicit sizes and
// returns it. Registering is optional: a type used without it gets a queue
// with default options on first use. Register when the default limit is
// wrong for the type, or to reserve storage up front so that the first ticks
// do not allocate.
//
// It fails with [ErrEventOptions] if opts is invalid and with
// [ErrEventRegistered] if E already has a queue.
func (b *EventBus) Register[E any](opts EventOptions) (*EventQueue[E], error) {
	if opts.Limit == 0 {
		opts.Limit = DefaultEventLimit
	}
	if opts.Reserve < 0 || opts.Limit < 0 || opts.Reserve > opts.Limit {
		return nil, fmt.Errorf("%w: %s: reserve %d, limit %d",
			ErrEventOptions, typeName[E](), opts.Reserve, opts.Limit)
	}
	if _, ok := b.queues[eventKey[E]{}]; ok {
		return nil, fmt.Errorf("%w: %s", ErrEventRegistered, typeName[E]())
	}
	return addEventQueue[E](b, opts), nil
}

// Queue returns the queue for event type E, creating it with default options
// if E has none yet. Creating a queue allocates; fetching an existing one
// does not.
func (b *EventBus) Queue[E any]() *EventQueue[E] {
	if q, ok := b.queues[eventKey[E]{}]; ok {
		return q.(*EventQueue[E])
	}
	opts := EventOptions{Limit: DefaultEventLimit}
	if b.limits != nil {
		if q, ok := b.limits.queues[eventKey[E]{}]; ok {
			opts.Limit = q.Limit()
		}
	}
	return addEventQueue[E](b, opts)
}

// addEventQueue creates and records E's queue. opts is already validated.
func addEventQueue[E any](b *EventBus, opts EventOptions) *EventQueue[E] {
	q := &EventQueue[E]{limit: opts.Limit}
	if opts.Reserve > 0 {
		q.read = make([]E, 0, opts.Reserve)
		q.write = make([]E, 0, opts.Reserve)
	}
	if b.queues == nil {
		b.queues = make(map[any]eventBuffer)
	}
	b.queues[eventKey[E]{}] = q
	b.order = append(b.order, q)
	return q
}

// Emit queues ev on E's queue; see [EventQueue.Emit] for visibility and for
// what false means. The first event of a type that has no queue creates one
// with default options.
func (b *EventBus) Emit[E any](ev E) bool {
	return b.Queue[E]().Emit(ev)
}

// Read returns the visible events of type E; see [EventQueue.Read]. A type
// that has no queue reads as empty and none is created.
func (b *EventBus) Read[E any]() []E {
	if q, ok := b.queues[eventKey[E]{}]; ok {
		return q.(*EventQueue[E]).Read()
	}
	return nil
}

// Queued returns the events of type E emitted since the last Swap; see
// [EventQueue.Queued]. A type that has no queue reads as empty.
func (b *EventBus) Queued[E any]() []E {
	if q, ok := b.queues[eventKey[E]{}]; ok {
		return q.(*EventQueue[E]).Queued()
	}
	return nil
}

// Swap is the tick boundary. For every event type, the events emitted since
// the previous Swap become visible and the events visible until now are
// discarded. Slices returned earlier by Read and Queued are invalid
// afterwards.
//
// Swap exchanges slice headers and never allocates or copies events. Its
// cost depends on the number of event types, not on the number of events.
func (b *EventBus) Swap() {
	for _, q := range b.order {
		q.swap()
	}
}

// Clear discards every visible and queued event of every type. Queues,
// their storage, limits and drop counts are kept. Use it when the world the
// bus belongs to is reset or restored.
func (b *EventBus) Clear() {
	for _, q := range b.order {
		q.clear()
	}
}

// Checkpoint copies every visible and queued event, for whoever rewinds the
// world the bus belongs to: events cross the boundary between two ticks, and
// [World.CheckpointResources] does not hold them. restore puts exactly those
// back, also more than once. Drop counts stay as they are.
func (b *EventBus) Checkpoint() (restore func()) {
	var queues []func()
	for _, q := range b.order {
		if f := q.save(); f != nil {
			queues = append(queues, f)
		}
	}
	return func() {
		b.Clear()
		for _, f := range queues {
			f()
		}
	}
}

// Dropped returns how many events of all types have been refused because a
// queue was at its limit.
func (b *EventBus) Dropped() uint64 {
	var n uint64
	for _, q := range b.order {
		n += q.Dropped()
	}
	return n
}
