package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"

	"uuid"
)

// WorldMode says how a world may change (blueprint §7). It is fixed when
// the world is created. The zero WorldMode is invalid.
type WorldMode uint8

const (
	// WorldEdit is the world of an open document. Only commands change its
	// authored and editor data: every change is attributed, undoable and
	// journaled. It does not tick, so gameplay never runs on it; its queued
	// command batches apply at the frame's safe point.
	WorldEdit WorldMode = iota + 1
	// WorldPlay is a world that simulates: a game, Play-in-Editor, an
	// agent's workspace, a headless run. Systems change its components
	// freely; commands are allowed but ephemeral (no undo). Its queued
	// batches apply at the start of each tick.
	WorldPlay

	worldModeCount = iota + 1
)

// String returns "edit" or "play".
func (m WorldMode) String() string {
	switch m {
	case WorldEdit:
		return "edit"
	case WorldPlay:
		return "play"
	}
	return fmt.Sprintf("WorldMode(%d)", uint8(m))
}

// accepts reports whether commands in a world of mode m may set fields of
// class c. An edit world takes authored and editor fields, which carry
// revisions and undo; runtime state must never leak into a scene file. A
// play world takes authored and runtime fields: editor fields are not part
// of a snapshot, so a play world cloned from an edit world has none. No
// world takes derived fields, which are recomputed.
func (m WorldMode) accepts(c PersistenceClass) bool {
	switch m {
	case WorldEdit:
		return c == Authored || c == Editor
	case WorldPlay:
		return c == Authored || c == Runtime
	}
	return false
}

// DefaultStateHashInterval is the number of ticks between automatic state
// hashes in a play world when none is configured: about once a second at
// the default tick rate. Decision record 0023 recommends a fixed interval
// per build, with every tick (an interval of 1) in the determinism canary
// and while a replay is verified.
const DefaultStateHashInterval = 60

// WorldConfig describes a world to create.
type WorldConfig struct {
	// Name is unique among the App's live worlds, such as "edit:room1",
	// "pie" or a workspace ID. Every API call names its world.
	Name string
	Mode WorldMode
	// Seed is the world's random-number seed. Every generator derives
	// from (seed, tick, system-name hash, stable entity ID).
	Seed uint64
	// StateHashInterval is the number of ticks between automatic state
	// hashes of a play world: a hash is taken at the end of every tick
	// whose number is a multiple of it. Zero means
	// [DefaultStateHashInterval]; a negative value turns automatic hashes
	// off. [World.StateHash] hashes on demand either way.
	StateHashInterval int
	// StepOnly makes a play world tick only when asked: it skips the App's
	// free ticks and runs one tick of its own for each tick requested with
	// [World.RequestTicks]. It counts its own ticks ([World.Tick]), which
	// its state hash, its random numbers and its command batches use, so
	// the same batches and inputs between the same steps give the same
	// hash however the App's clock runs. It has its own input
	// ([World.Input]), applied on its ticks only, and its own events
	// ([World.Events]). An agent's workspace in the live editor is
	// step-only (blueprint §10).
	StepOnly bool
}

// WorldHooks is a plugin's world factory (blueprint §7): how it sets up and
// tears down its world-scoped state (entities, physics, navigation,
// scripts, audio emitters) for each world. Register it from Build with
// [App.AddWorldHooks]. Either function may be nil.
//
// World-scoped state lives in the world's resources (see
// [World.SetResource]), never on the plugin or the App, so an edit world
// and a play world alive together cannot share it by accident.
type WorldHooks struct {
	// Owner names who registered the hooks, for messages; normally the
	// plugin ID.
	Owner string
	// Create sets up the plugin's state for w. Hooks run in the order they
	// were registered, which is plugin lifecycle order.
	Create func(w *World) error
	// Destroy tears it down. Hooks run in reverse order.
	Destroy func(w *World) error
}

// StateHashRecord is one state hash and the tick whose end it was taken at.
type StateHashRecord struct {
	Tick uint64
	Hash uint64
}

// hashSource is a named contributor to the state hash.
type hashSource struct {
	name string
	fn   func(*StateHasher)
}

// World is one world of an App: the unit that is edited, simulated,
// snapshotted and named by API calls (blueprint §7). One process holds
// several at once: the edit world of each open document, a play world,
// agents' workspaces.
//
// A world holds its world-scoped resources, its [CommandBus], its mode and
// seed, and the sources of its state hash. Entities arrive with the world
// plugin, which keeps them in a world resource and serves the bus through
// [CommandBus.SetTarget].
//
// The App owns the simulation clock and event bus (see [App.Clock],
// [App.Events]). Ordinary play worlds follow the App's tick. A step-only
// world has its own counter, input and events, and advances only on request
// ([World.RequestTicks]).
//
// A World is not synchronized: use it on the goroutine that drives the
// App. Other goroutines go through [World.Do] (or app.Do), apart from
// [World.Epoch], which any goroutine may read.
//
//god3:scope
type World struct {
	scratch         scratchArena
	app             *App
	name            string
	mode            WorldMode
	seed            uint64
	alive           bool
	readOnly        bool
	resources       map[any]any
	manifest        map[any]resourceCapture
	resourceVersion uint64
	captures        []resourceCapture // the manifest in order, at capturesVersion
	capturesVersion uint64
	bus             CommandBus
	epoch           atomic.Uint64 // see Epoch

	hashEvery   int // 0: off
	hasher      StateHasher
	hashSources []hashSource // sorted by name
	hashFns     []func(StateHashRecord)
	lastHash    StateHashRecord
	hashed      bool

	// Step-only worlds (WorldConfig.StepOnly).
	stepOnly bool
	tick     uint64 // its own tick
	pending  int    // requested ticks not yet run
	stepping bool   // it takes part in the App's current tick
	input    *Input // its own input (input_world.go)
	events   *EventBus
}

// StepOnly reports whether the world ticks only when asked; see
// [WorldConfig.StepOnly].
func (w *World) StepOnly() bool { return w.stepOnly }

// Tick returns the world's tick: its own for a step-only world, the App
// clock's otherwise.
func (w *World) Tick() uint64 {
	if w.stepOnly {
		return w.tick
	}
	return w.app.frame.clock.tick
}

// RequestTicks asks for n more ticks of a step-only world. They run one
// per App tick, from the next one. While the App's clock gives no ticks,
// because it is paused, held by the [AppState] or at time scale 0, the App
// runs ticks for them anyway, and its other play worlds tick with them.
func (w *World) RequestTicks(n int) error {
	if !w.stepOnly {
		return Codef(CodeInvalid, "world %q is not step-only; request ticks from the App's clock", w.name)
	}
	if n < 0 {
		return Codef(CodeInvalid, "a negative tick request (%d)", n)
	}
	w.pending += n
	return nil
}

// CancelTicks takes n of the pending ticks of a step-only world back, or all
// of them if there are fewer. n <= 0 does nothing.
func (w *World) CancelTicks(n int) { w.pending -= min(w.pending, max(n, 0)) }

// stepsAsked returns the most ticks that a step-only world still waits for.
func (a *App) stepsAsked() int {
	n := 0
	for _, w := range a.sim.worlds {
		n = max(n, w.pending)
	}
	return n
}

// PendingTicks returns the requested ticks of a step-only world that have
// not run yet.
func (w *World) PendingTicks() int { return w.pending }

// SetTick sets a step-only world's tick and drops its pending ticks, as a
// restore of one of its snapshots does. The App's clock is not touched.
func (w *World) SetTick(tick uint64) error {
	if !w.stepOnly {
		return Codef(CodeInvalid, "world %q is not step-only; restore the App's clock instead", w.name)
	}
	w.tick, w.pending = tick, 0
	return nil
}

// Ticking reports whether the world takes part in the App's current tick:
// every play world does, except a step-only one with no tick requested.
// FixedUpdate systems that run per world skip a world that is not.
func (w *World) Ticking() bool { return w.mode == WorldPlay && (!w.stepOnly || w.stepping) }

// Events returns the event bus that per-world systems use when they run on w:
// its own for a step-only world, swapped on that world's ticks only, and the
// App's otherwise. A type registered on the App's bus has the same limit on a
// world's own.
func (w *World) Events() *EventBus {
	if w.events != nil {
		return w.events
	}
	return &w.app.frame.events
}

// Name returns the world's name.
func (w *World) Name() string { return w.name }

// Mode returns the world's mode.
func (w *World) Mode() WorldMode { return w.mode }

// Seed returns the world's random-number seed.
func (w *World) Seed() uint64 { return w.seed }

// Rand returns the random-number generator of the running system c for the
// entity with stable ID entity in this world, keyed by (the world's seed,
// c's tick, c's system-name hash, entity); see [NewRand]. Pass the zero ID
// for numbers that belong to no entity. The same world, tick, system and
// entity always give the same numbers, however the schedule or the entity
// storage are laid out.
func (w *World) Rand(c *SystemCtx, entity uuid.UUID) Rand {
	tick := c.Time().Tick
	if w.stepOnly {
		tick = w.tick
	}
	return NewRand(w.seed, tick, c.key, entity)
}

// App returns the App the world belongs to.
func (w *World) App() *App { return w.app }

// Alive reports whether the world has not been destroyed.
func (w *World) Alive() bool { return w.alive }

// Commands returns the world's command bus.
func (w *World) Commands() *CommandBus { return &w.bus }

// ReadOnly reports whether the world refuses command batches.
func (w *World) ReadOnly() bool { return w.readOnly }

// SetReadOnly turns the world's read-only switch on or off. While it is on,
// every batch is refused with [CodeDenied] (blueprint §10, read-only
// toggle). Batches already queued still apply.
func (w *World) SetReadOnly(on bool) { w.readOnly = on }

// SetResource stores v as the world's resource of type T, replacing any
// previous value of that type. World resources work like App resources
// (see [App.SetResource]) but belong to one world: two worlds of one App
// each have their own.
func (w *World) SetResource[T any](v T) {
	if w.resources == nil {
		w.resources = make(map[any]any)
	}
	w.resourceVersion++
	delete(w.manifest, resourceKey[T]{})
	w.resources[resourceKey[T]{}] = v
}

// Resource returns the world's resource of type T and whether one is set.
func (w *World) Resource[T any]() (T, bool) {
	v, ok := w.resources[resourceKey[T]{}]
	if !ok {
		var zero T
		return zero, false
	}
	t, _ := v.(T)
	return t, true
}

// MustResource returns the world's resource of type T and panics if none is
// set.
func (w *World) MustResource[T any]() T {
	v, ok := w.Resource[T]()
	if !ok {
		panic(fmt.Sprintf("core: world %q has no resource of type %s", w.name, typeName[T]()))
	}
	return v
}

// HasResource reports whether the world has a resource of type T.
func (w *World) HasResource[T any]() bool {
	_, ok := w.resources[resourceKey[T]{}]
	return ok
}

// RemoveResource deletes the world's resource of type T and reports
// whether one was set.
func (w *World) RemoveResource[T any]() bool {
	_, ok := w.resources[resourceKey[T]{}]
	if ok {
		w.resourceVersion++
		delete(w.manifest, resourceKey[T]{})
	}
	delete(w.resources, resourceKey[T]{})
	return ok
}

// Epoch returns the world's epoch: a counter that changes whenever the
// world stops being the one a caller looked at, because it was restored
// from a snapshot, its play session stopped, or it was destroyed. A thunk
// queued through [World.Do] carries the epoch it was queued in and is
// discarded if it changed (blueprint §5.5, §15). Any goroutine may call it.
func (w *World) Epoch() uint64 { return w.epoch.Load() }

// Restarted starts a new epoch. Whoever replaces the world's contents as a
// whole (a snapshot restore, the end of a play session) calls it on the
// goroutine that drives the App, so that requests queued against the old
// contents are discarded instead of applied to the new ones. Destroying a
// world starts a new epoch too. Do not replace a world from its own batch
// result handler.
func (w *World) Restarted() {
	b := &w.bus
	if len(b.queue) != 0 && b.busy {
		panic("core: cannot restart a world during command dispatch")
	}
	w.epoch.Add(1)
	w.scratch.release()
	b.dropped += uint64(len(b.queue))
	clear(b.queue)
	clear(b.cmdBuf)
	clear(b.preBuf)
	b.queue, b.cmdBuf, b.preBuf = b.queue[:0], b.cmdBuf[:0], b.preBuf[:0]
}

// ErrWorldChanged is what [World.Do] returns, wrapped in a [CodedError]
// with [CodeConflict], when the world was restored, stopped or destroyed
// between the call and the safe point: the thunk did not run.
const ErrWorldChanged Error = "core: the world changed before the request ran"

// Do runs fn at the App's next safe point, like [App.Do], unless the world
// has started a new epoch by then (see [World.Epoch]) or was destroyed; fn
// then does not run and Do returns an error wrapping [ErrWorldChanged].
// Any goroutine may call it, under the same rules as App.Do.
func (w *World) Do(ctx context.Context, fn func() error) error {
	e := w.epoch.Load()
	return w.app.Do(ctx, func() error {
		if err := w.changedSince(e); err != nil {
			return err
		}
		return fn()
	})
}

// Post queues fn like [App.Post]; it is dropped if the world starts a new
// epoch or is destroyed before the safe point.
func (w *World) Post(fn func()) error {
	e := w.epoch.Load()
	return w.app.Post(func() {
		if w.changedSince(e) == nil {
			fn()
		}
	})
}

func (w *World) changedSince(epoch uint64) error {
	if !w.alive || w.epoch.Load() != epoch {
		return &CodedError{Code: CodeConflict, Msg: fmt.Sprintf("world %q was restored, stopped or destroyed; re-read it", w.name), Err: ErrWorldChanged}
	}
	return nil
}

// ErrWorld reports a world that cannot be created, found or destroyed: a
// bad config, a duplicate name, a world of another App, or one already
// destroyed.
const ErrWorld Error = "core: world error"

// AddStateHashSource adds a named contributor to the world's state hash.
// fn feeds the hasher everything its owner holds that the simulation can
// observe, in a fixed order: the world plugin feeds simulation components
// in stable-ID order, field by field, with the generated HashState
// methods; others feed RNG state, queued events, pending async jobs and
// script checkpoints. Sources run in name order, each after its name, so
// the hash does not depend on registration order. A name may be used once.
func (w *World) AddStateHashSource(name string, fn func(*StateHasher)) error {
	if name == "" || fn == nil {
		return fmt.Errorf("%w: AddStateHashSource needs a name and a function", ErrWorld)
	}
	i, found := slices.BinarySearchFunc(w.hashSources, name, func(s hashSource, n string) int {
		switch {
		case s.name < n:
			return -1
		case s.name > n:
			return 1
		}
		return 0
	})
	if found {
		return fmt.Errorf("%w: world %q already has a state hash source %q", ErrWorld, w.name, name)
	}
	w.hashSources = slices.Insert(w.hashSources, i, hashSource{name: name, fn: fn})
	return nil
}

// StateHash returns the world's state hash now: the App's tick, the
// world's seed, then every hash source in name order. It is what
// sim.state_hash returns. At a tick boundary it is the hash of the state
// after that tick. It allocates nothing beyond what the sources do.
func (w *World) StateHash() uint64 {
	w.app.sim.callbacks++
	defer func() { w.app.sim.callbacks-- }()
	w.hasher = NewStateHasher(0)
	h := &w.hasher
	h.Uint64(w.Tick())
	h.Uint64(w.seed)
	if w.input != nil {
		h.String("core.input")
		w.input.snap.hashTo(h)
	}
	for i := range w.hashSources {
		s := &w.hashSources[i]
		h.String(s.name)
		s.fn(h)
	}
	return h.Sum64()
}

// StateHashInterval returns the number of ticks between automatic state
// hashes, or 0 if they are off.
func (w *World) StateHashInterval() int { return w.hashEvery }

// SetStateHashInterval changes the number of ticks between automatic state
// hashes; see [WorldConfig.StateHashInterval]. A replay verifier sets 1 to
// find the first divergent tick.
func (w *World) SetStateHashInterval(n int) {
	switch {
	case n == 0:
		w.hashEvery = DefaultStateHashInterval
	case n < 0:
		w.hashEvery = 0
	default:
		w.hashEvery = n
	}
}

// OnStateHash adds a function called with every automatic state hash, at
// the end of its tick. The soak test, the replay recorder and the
// determinism canary attach here.
func (w *World) OnStateHash(fn func(StateHashRecord)) { w.hashFns = append(w.hashFns, fn) }

// LastStateHash returns the most recent automatic state hash, and false if
// none has been taken.
func (w *World) LastStateHash() (StateHashRecord, bool) { return w.lastHash, w.hashed }

// simState is the App's share of worlds, schemas and command buses. It
// lives in its own field so the App's lifecycle code stays as it was.
type simState struct {
	schemas    SchemaRegistry
	hooks      []WorldHooks
	worlds     []*World // live worlds, in creation order
	safePoint  bool     // the edit-world drain is registered at the safe point
	callbacks  int      // hooks and callbacks may nest
	destroying int      // destroy hooks may release dependent worlds
}

// Schemas returns the App's component schema registry. Plugins register
// their components in it from Build.
func (a *App) Schemas() *SchemaRegistry { return &a.sim.schemas }

// AddWorldHooks registers a world factory. Plugins call it from Build; it
// fails with [ErrLifecycle] once the schedule is built, so every world
// sees every hook.
func (a *App) AddWorldHooks(h WorldHooks) error {
	if a.state != stateNew && (a.state != stateStarting || a.sched != nil) {
		return fmt.Errorf("%w: AddWorldHooks called on a %s app (register world hooks in Build)", ErrLifecycle, a.state)
	}
	a.sim.hooks = append(a.sim.hooks, h)
	return nil
}

// CreateWorld creates a world and runs every world hook's Create on it, in
// registration order. If one fails, the Destroy hooks of those that
// succeeded run in reverse order, and the error joins every failure.
//
// It may be called from Init onwards, between frames or from an app.Do
// thunk, but not from a system. It fails with [ErrWorld] for an empty or
// duplicate name or an invalid mode.
func (a *App) CreateWorld(cfg WorldConfig) (*World, error) {
	if err := a.worldCallAllowed("CreateWorld"); err != nil {
		return nil, err
	}
	if cfg.Name == "" {
		return nil, fmt.Errorf("%w: a world needs a name", ErrWorld)
	}
	if cfg.Mode == 0 || cfg.Mode >= worldModeCount {
		return nil, fmt.Errorf("%w: world %q has invalid mode %s", ErrWorld, cfg.Name, cfg.Mode)
	}
	if cfg.StepOnly && cfg.Mode != WorldPlay {
		return nil, fmt.Errorf("%w: world %q: only a play world can be step-only", ErrWorld, cfg.Name)
	}
	if _, ok := a.World(cfg.Name); ok {
		return nil, fmt.Errorf("%w: a world named %q already exists", ErrWorld, cfg.Name)
	}
	w := &World{app: a, name: cfg.Name, mode: cfg.Mode, seed: cfg.Seed, alive: true, stepOnly: cfg.StepOnly}
	w.bus.world = w
	if cfg.StepOnly {
		w.input = new(Input)
		w.events = &EventBus{limits: &a.frame.events}
	}
	w.SetStateHashInterval(cfg.StateHashInterval)
	a.sim.callbacks++
	defer func() { a.sim.callbacks-- }()
	for i, h := range a.sim.hooks {
		if h.Create == nil {
			continue
		}
		if err := h.Create(w); err != nil {
			createErr := fmt.Errorf("core: create world %q: hook %q: %w", w.name, h.Owner, err)
			w.alive = false
			w.scratch.release()
			return nil, errors.Join(createErr, a.runDestroyHooks(w, i))
		}
	}
	if cfg.Mode == WorldEdit && !a.sim.safePoint {
		a.sim.safePoint = true
		a.addSafePoint(a.drainEditWorlds)
	}
	a.sim.worlds = append(a.sim.worlds, w)
	return w, nil
}

// DestroyWorld runs every world hook's Destroy on w in reverse order, even
// if one fails, and removes the world. Batches still queued on its bus are
// dropped and counted. With the last play world that ticks with the App go the
// events on the App's bus, so the next world does not hear them. All failures
// are joined.
func (a *App) DestroyWorld(w *World) error {
	if err := a.worldCallAllowed("DestroyWorld"); err != nil {
		return err
	}
	i := slices.Index(a.sim.worlds, w)
	if w == nil || w.app != a || i < 0 {
		return fmt.Errorf("%w: DestroyWorld: not a live world of this app", ErrWorld)
	}
	a.sim.worlds = slices.Delete(a.sim.worlds, i, i+1)
	return a.destroy(w)
}

func (a *App) destroy(w *World) error {
	w.alive = false
	w.Restarted()
	err := a.runDestroyHooks(w, len(a.sim.hooks))
	if w.onAppClock() && !slices.ContainsFunc(a.sim.worlds, (*World).onAppClock) {
		a.frame.events.Clear()
	}
	return err
}

// onAppClock reports whether w ticks with the App and shares its events.
func (w *World) onAppClock() bool { return w.mode == WorldPlay && !w.stepOnly }

// runDestroyHooks runs the Destroy hooks of hooks[:n] in reverse order.
func (a *App) runDestroyHooks(w *World, n int) error {
	a.sim.callbacks++
	a.sim.destroying++
	defer func() {
		a.sim.callbacks--
		a.sim.destroying--
	}()
	var errs []error
	for i := n - 1; i >= 0; i-- {
		h := a.sim.hooks[i]
		if h.Destroy == nil {
			continue
		}
		if err := h.Destroy(w); err != nil {
			errs = append(errs, fmt.Errorf("core: destroy world %q: hook %q: %w", w.name, h.Owner, err))
		}
	}
	return errors.Join(errs...)
}

// destroyWorlds destroys every live world, newest first. Shutdown calls it
// before any plugin shuts down, so world hooks still find their plugins.
func (a *App) destroyWorlds() error {
	var errs []error
	for len(a.sim.worlds) > 0 {
		n := len(a.sim.worlds) - 1
		w := a.sim.worlds[n]
		a.sim.worlds = a.sim.worlds[:n]
		errs = append(errs, a.destroy(w))
	}
	return errors.Join(errs...)
}

func (a *App) worldCallAllowed(method string) error {
	if a.state != stateRunning && (a.state != stateStarting || a.sched == nil) {
		return fmt.Errorf("%w: %s called on a %s app (create worlds from Init onwards)", ErrLifecycle, method, a.state)
	}
	if a.sched.running {
		return fmt.Errorf("%w: %s called from a system", ErrLifecycle, method)
	}
	if a.sim.callbacks != 0 && !(method == "DestroyWorld" && a.sim.destroying == a.sim.callbacks) {
		return fmt.Errorf("%w: %s called from a world callback", ErrLifecycle, method)
	}
	return nil
}

// World returns the live world with the given name.
func (a *App) World(name string) (*World, bool) {
	for _, w := range a.sim.worlds {
		if w.name == name {
			return w, true
		}
	}
	return nil, false
}

// Worlds returns the live worlds in creation order.
func (a *App) Worlds() []*World { return slices.Clone(a.sim.worlds) }

// tickBegin runs at the start of every tick, after the event bus swap and
// before the FixedUpdate systems: each play world applies the command
// batches due at this tick.
func (a *App) tickBegin() {
	tick := a.frame.clock.tick
	for _, w := range a.sim.worlds {
		if w.mode != WorldPlay {
			continue
		}
		if w.stepOnly {
			w.stepping = w.pending > 0
			if !w.stepping {
				continue
			}
			w.pending--
			w.tick++
			w.events.Swap()
			w.input.tick(w.tick)
			w.bus.drain(w.tick, false)
			continue
		}
		w.bus.drain(tick, false)
	}
}

// tickEnd runs at the end of every tick, after the FixedUpdate systems:
// each play world takes its automatic state hash when the tick is due.
func (a *App) tickEnd() {
	a.sim.callbacks++
	defer func() { a.sim.callbacks-- }()
	for _, w := range a.sim.worlds {
		if !w.Ticking() {
			continue
		}
		w.stepping = false
		tick := w.Tick()
		if w.hashEvery == 0 || tick%uint64(w.hashEvery) != 0 {
			continue
		}
		rec := StateHashRecord{Tick: tick, Hash: w.StateHash()}
		w.lastHash, w.hashed = rec, true
		for _, fn := range w.hashFns {
			fn(rec)
		}
	}
}

// drainEditWorlds applies the queued batches of every edit world. It runs
// at the frame's safe point.
func (a *App) drainEditWorlds() {
	for _, w := range a.sim.worlds {
		if w.mode == WorldEdit {
			w.bus.drain(0, true)
		}
	}
}
