package core

import (
	"fmt"
	"slices"
)

// Stage is one step of the frame pipeline. A frame runs the stages in the
// order of the constants below; FixedUpdate runs zero or more times per
// frame, once per simulation tick.
type Stage uint8

// The frame stages, in the order a frame runs them.
const (
	// PreUpdate turns queued outside input (OS events, finished assets,
	// app.Do requests) into tick-stamped commands.
	PreUpdate Stage = iota
	// FixedUpdate is one simulation tick. It is the deterministic stage.
	FixedUpdate
	// Update runs once per frame: camera, pose evaluation, game-UI view data.
	Update
	// PostUpdate propagates interpolated transforms and extracts the frame
	// packet.
	PostUpdate
	// Render draws from the frame packet.
	Render
	// PostRender records frame metrics and advances deferred deletion.
	PostRender

	stageCount = iota // number of stages
)

// String returns the stage's name as written in code, such as "FixedUpdate".
func (s Stage) String() string {
	switch s {
	case PreUpdate:
		return "PreUpdate"
	case FixedUpdate:
		return "FixedUpdate"
	case Update:
		return "Update"
	case PostUpdate:
		return "PostUpdate"
	case Render:
		return "Render"
	case PostRender:
		return "PostRender"
	}
	return fmt.Sprintf("Stage(%d)", uint8(s))
}

// System is a unit of per-frame work together with everything the scheduler
// needs to know about it. Register one with [App.AddSystem]:
//
//	app.AddSystem(core.FixedUpdate, core.System{
//	    Name:   "physics.integrate",
//	    Reads:  core.Types(core.T[Velocity](), core.T[Collider]()),
//	    Writes: core.Types(core.T[Transform]()),
//	    After:  []string{"input.intents"},
//	    Run:    integrate,
//	})
//
// A system declares everything shared that it touches. The declarations do
// two jobs. At startup the scheduler uses them to find conflicting systems
// (see [App.Start]); two systems that conflict must be ordered by After or
// Before. While running, in checked mode, a system that touches something it
// did not declare panics with an *[AccessError].
//
// A type listed in a write field may also be read; listing it in the read
// field too is allowed and changes nothing.
type System struct {
	// Name identifies the system. It is unique across all stages, breaks
	// ties in the canonical order, and is what After and Before refer to.
	// By convention it is lowercase dotted "area.name".
	Name string

	// Reads and Writes list the component types the system reads and writes.
	Reads  []TypeID
	Writes []TypeID

	// ReadsRes and WritesRes list the resource types the system reads and
	// writes. Replacing or removing a resource is a write; so is changing
	// the value a pointer-typed resource points to.
	ReadsRes  []TypeID
	WritesRes []TypeID

	// Emits and Consumes list the event types the system emits (with
	// [SystemCtx.Emit]) and consumes (with [SystemCtx.Events]). Neither
	// implies the other. Events are delivered one tick late, so they never
	// make two systems conflict.
	Emits    []TypeID
	Consumes []TypeID

	// Exclusive marks a system that needs the whole world. It may touch
	// anything, and it conflicts with every system in its stage that is
	// exclusive or declares a component or a resource. It always runs
	// alone (see Alone).
	Exclusive bool

	// Alone marks a system that must not run at the same time as any other
	// system, such as one that changes the world's structure (spawns,
	// destroys, adds or removes components) or touches state no
	// declaration names. With parallel execution on (see
	// [App.SetSystemWorkers]) it gets a batch of its own, at its place in
	// the canonical order. Unlike Exclusive it conflicts with nothing at
	// startup, so it adds no ordering requirement, and in serial execution
	// it changes nothing. A system that declares no component, resource or
	// event at all runs alone whatever this says.
	Alone bool

	// After names systems of the same stage that must run before this one;
	// Before names systems of the same stage that must run after it. Every
	// name must be registered in the same stage.
	After  []string
	Before []string

	// Run is the system's body. It is called once each time its stage runs,
	// with a context that stays valid only for the duration of the call.
	Run func(*SystemCtx)
}

// clone returns a copy of s that shares no slice with it, so a caller that
// reuses its declaration slices cannot change a registered system.
func (s System) clone() System {
	s.Reads = slices.Clone(s.Reads)
	s.Writes = slices.Clone(s.Writes)
	s.ReadsRes = slices.Clone(s.ReadsRes)
	s.WritesRes = slices.Clone(s.WritesRes)
	s.Emits = slices.Clone(s.Emits)
	s.Consumes = slices.Clone(s.Consumes)
	s.After = slices.Clone(s.After)
	s.Before = slices.Clone(s.Before)
	return s
}

// SystemCtx is a running system's view of shared state: the one door through
// which it reaches anything it declared. Each system has its own SystemCtx,
// which carries that system's declarations, so every access through it can
// be checked against them.
//
// In checked mode (the default; see [App.SetAccessChecks]) an access the
// system did not declare panics with an *[AccessError]. An undeclared access
// is a programmer error, and the panic is not recovered by the scheduler.
// With checks off the accessors do no checking.
//
// The check covers what goes through the SystemCtx. It cannot see a system
// that reaches shared state some other way, such as an *App captured by its
// closure, and it cannot see a write made through a pointer the system
// obtained with a read; keeping systems to this door is a job for lints.
//
// A SystemCtx is valid only during the Run call it was passed to. Do not
// retain it or pass it to another goroutine.
//
// With parallel execution on (see [App.SetSystemWorkers]), systems of one
// batch run at the same time on different goroutines. The resource and
// event accessors on SystemCtx stay safe then: they synchronize the
// registries they look things up in. A system that reaches the App's or a
// world's resources some other way must not add or remove one.
type SystemCtx struct {
	app     *App
	name    string
	key     uint64 // SystemKey(name)
	plugin  string
	id      int
	stage   Stage
	checked bool
	access  accessSet
	// shared is true when the system runs in a parallel batch: lookups in
	// the resource registry and the event bus then go through sched.mu.
	shared bool
	// evq caches the last event queue a shared system looked up. Queues
	// are never removed from a bus, so an entry is good until bus changes.
	evq any
	// bus is the event bus of the world a per-world system runs on, or nil
	// for the App's; see SetWorld.
	bus *EventBus
}

// SetWorld makes the running system use the event bus of w ([World.Events])
// until the next call; nil goes back to the App's. Whatever runs one system on
// several worlds calls it before each world, and with nil at the end.
func (c *SystemCtx) SetWorld(w *World) {
	var bus *EventBus
	if w != nil {
		bus = w.events
	}
	if bus != c.bus {
		c.bus, c.evq = bus, nil
	}
}

// events returns the bus the system uses now.
func (c *SystemCtx) events() *EventBus {
	if c.bus != nil {
		return c.bus
	}
	return &c.app.frame.events
}

// System returns the name of the running system.
func (c *SystemCtx) System() string { return c.name }

// Key returns the hash of the system's name, [SystemKey]: what keys the
// system's random numbers, never its index in the schedule.
func (c *SystemCtx) Key() uint64 { return c.key }

// Plugin returns the ID of the plugin whose Build registered the system,
// or "" for one registered outside a Build.
func (c *SystemCtx) Plugin() string { return c.plugin }

// ID returns the system's index in the built schedule: 0 to
// [App.SystemCount] - 1, unique across stages, in stage then canonical
// order. A [SystemObserver] can index its own per-system state with it.
func (c *SystemCtx) ID() int { return c.id }

// Stage returns the stage the system is running in.
func (c *SystemCtx) Stage() Stage { return c.stage }

// CheckRead asserts that the system declared a read of key (for an event, a
// consume). In checked mode it panics with an *[AccessError] if not; with
// checks off it does nothing. It does not allocate.
//
// Code that hands shared state to systems calls this before every read it
// serves. The resource and event accessors on SystemCtx already do.
func (c *SystemCtx) CheckRead(key AccessKey) {
	if c.checked && !c.access.allows(key, accessRead) {
		c.undeclared(key, false)
	}
}

// CheckWrite asserts that the system declared a write of key (for an event,
// an emit). In checked mode it panics with an *[AccessError] if not; with
// checks off it does nothing. It does not allocate.
func (c *SystemCtx) CheckWrite(key AccessKey) {
	if c.checked && !c.access.allows(key, accessWrite) {
		c.undeclared(key, true)
	}
}

// undeclared panics with the access error. It is kept out of the check
// methods so they stay small enough to inline.
func (c *SystemCtx) undeclared(key AccessKey, write bool) {
	panic(&AccessError{System: c.name, Stage: c.stage, Key: key, Write: write})
}

// Resource returns the App's resource of type T and whether one is set, like
// [App.Resource]. The system must declare T in ReadsRes or WritesRes.
func (c *SystemCtx) Resource[T any]() (T, bool) {
	c.CheckRead(AccessKey{Kind: AccessResource, Type: TypeID{typeKey[T]{}}})
	if c.shared {
		mu := &c.app.sched.mu
		mu.RLock()
		v, ok := c.app.Resource[T]()
		mu.RUnlock()
		return v, ok
	}
	return c.app.Resource[T]()
}

// MustResource returns the App's resource of type T and panics if none is
// set, like [App.MustResource]. The system must declare T in ReadsRes or
// WritesRes.
func (c *SystemCtx) MustResource[T any]() T {
	v, ok := c.Resource[T]()
	if !ok {
		panic(fmt.Sprintf("core: no resource of type %s", typeName[T]()))
	}
	return v
}

// HasResource reports whether a resource of type T is set, like
// [App.HasResource]. The system must declare T in ReadsRes or WritesRes.
func (c *SystemCtx) HasResource[T any]() bool {
	_, ok := c.Resource[T]()
	return ok
}

// SetResource stores v as the App's resource of type T, like
// [App.SetResource]. The system must declare T in WritesRes.
func (c *SystemCtx) SetResource[T any](v T) {
	c.CheckWrite(AccessKey{Kind: AccessResource, Type: TypeID{typeKey[T]{}}})
	if c.shared {
		mu := &c.app.sched.mu
		mu.Lock()
		defer mu.Unlock()
	}
	c.app.SetResource[T](v)
}

// RemoveResource deletes the App's resource of type T and reports whether
// one was set, like [App.RemoveResource]. The system must declare T in
// WritesRes.
func (c *SystemCtx) RemoveResource[T any]() bool {
	c.CheckWrite(AccessKey{Kind: AccessResource, Type: TypeID{typeKey[T]{}}})
	if c.shared {
		mu := &c.app.sched.mu
		mu.Lock()
		defer mu.Unlock()
	}
	return c.app.RemoveResource[T]()
}

// Emit queues ev on the simulation event bus, like [EventBus.Emit]: every
// system sees it during the next tick, and none sees it in this one. It
// reports false if the event was dropped because the queue was at its limit.
// The system must declare E in Emits.
//
// A per-world system that runs on a step-only world uses that world's own bus
// (see [World.Events]), here and in [SystemCtx.Events].
//
// Emit may be called in any stage; an event emitted outside FixedUpdate is
// visible in the next tick that runs. Emit allocates only when E's queue
// does (see [EventQueue.Emit]).
func (c *SystemCtx) Emit[E any](ev E) bool {
	c.CheckWrite(AccessKey{Kind: AccessEvent, Type: TypeID{typeKey[E]{}}})
	if c.shared {
		return sharedQueue[E](c, true).Emit(ev)
	}
	return c.events().Emit(ev)
}

// Events returns the events of type E visible in this tick, in the order
// they were emitted, like [EventBus.Read]: those emitted during the previous
// tick, or between the two. The system must declare E in Consumes.
//
// The slice is the bus's own buffer. Treat it as read-only and do not keep
// it past the end of the Run call. Events does not allocate.
//
// The bus is swapped once per tick, not per frame. Outside FixedUpdate,
// Events returns what the frame's last tick could see: a frame without a
// tick sees the same events again, and a frame with several ticks sees only
// the last tick's. Presentation code that must not miss an event reads it
// in FixedUpdate.
func (c *SystemCtx) Events[E any]() []E {
	c.CheckRead(AccessKey{Kind: AccessEvent, Type: TypeID{typeKey[E]{}}})
	if c.shared {
		if q := sharedQueue[E](c, false); q != nil {
			return q.Read()
		}
		return nil
	}
	return c.events().Read[E]()
}

// sharedQueue returns E's queue on the simulation bus for a system in a
// parallel batch, creating it if create is set, or nil. The bus's queue map
// is read under sched.mu and written under its write lock. Two systems
// that emit one event type never share a batch, so the queue itself needs
// no lock: an emitter appends to its write buffer and consumers read its
// read buffer.
func sharedQueue[E any](c *SystemCtx, create bool) *EventQueue[E] {
	if q, ok := c.evq.(*EventQueue[E]); ok {
		return q
	}
	mu, bus := &c.app.sched.mu, c.events()
	mu.RLock()
	b, ok := bus.queues[eventKey[E]{}]
	mu.RUnlock()
	var q *EventQueue[E]
	switch {
	case ok:
		q = b.(*EventQueue[E])
	case !create:
		return nil
	default:
		mu.Lock()
		q = bus.Queue[E]()
		mu.Unlock()
	}
	c.evq = q
	return q
}

// Time returns the reading of the clocks for this call: the tick being
// simulated and, for presentation stages, the frame's delta and
// interpolation alpha. See [FrameTime] for which fields a FixedUpdate system
// may use. It needs no declaration.
func (c *SystemCtx) Time() FrameTime { return c.app.Time() }
