package core

import (
	"errors"
	"fmt"
	"slices"
	"uuid"
)

// AuthorKind says what kind of party made a change. Every command batch
// records its [Author]; history, the audit log and change events show it
// (blueprint §10: "every operation records its author").
type AuthorKind uint8

// The author kinds. The zero AuthorKind is invalid: a batch without an
// author is rejected.
const (
	// AuthorEngine is the engine itself: an asset that became ready, a
	// hot reload, a level transition.
	AuthorEngine AuthorKind = iota + 1
	// AuthorPlayer is a player of a running game, through input.
	AuthorPlayer
	// AuthorEditor is a human working in the editor. ID tells users apart
	// if there are several.
	AuthorEditor
	// AuthorAgent is an agent session. ID is the session number.
	AuthorAgent
	// AuthorReplay is a replay driver acting on its own account (seeking,
	// re-basing). Batches read back from a recording keep the authors they
	// were recorded with.
	AuthorReplay
	// AuthorExternal marks a checked whole-document replacement. It is
	// reserved for the edit world's external-change barrier.
	AuthorExternal

	authorKindCount = iota + 1
)

// String returns the kind's name, such as "agent".
func (k AuthorKind) String() string {
	switch k {
	case AuthorEngine:
		return "engine"
	case AuthorPlayer:
		return "player"
	case AuthorEditor:
		return "editor"
	case AuthorAgent:
		return "agent"
	case AuthorReplay:
		return "replay"
	case AuthorExternal:
		return "external"
	}
	return fmt.Sprintf("AuthorKind(%d)", uint8(k))
}

// Author identifies who made a change: a kind, and an ID within the kind
// (an agent session number, an editor user). It is a plain comparable value.
type Author struct {
	Kind AuthorKind
	ID   uint32
}

// Valid reports whether the author's kind is defined.
func (a Author) Valid() bool { return a.Kind > 0 && a.Kind < authorKindCount }

// String returns "kind:id", such as "agent:3".
func (a Author) String() string { return fmt.Sprintf("%s:%d", a.Kind, a.ID) }

// FieldRef names one field of one component of one entity. The entity is
// its stable ID, never a runtime handle: commands come from outside the
// simulation (agents, the editor, replays) and must mean the same thing in
// every run.
type FieldRef struct {
	Entity    uuid.UUID
	Component ComponentID
	Field     FieldID
}

// String formats the reference for messages.
func (r FieldRef) String() string {
	return fmt.Sprintf("%s/%d/%d", r.Entity, r.Component, r.Field)
}

// Command sets one field to a value. Commands are field-level (blueprint
// §10), so two authors who change different fields of one component never
// overwrite each other's work, and the inverse of a command is the field's
// previous value: no command hand-writes its undo.
//
// Structural commands (spawn, destroy, add and remove a component) need
// entity storage and arrive with the world plugin.
type Command struct {
	Field FieldRef
	Value Value
}

// SetField returns the command that sets one field.
func SetField(entity uuid.UUID, component ComponentID, field FieldID, v Value) Command {
	return Command{Field: FieldRef{Entity: entity, Component: component, Field: field}, Value: v}
}

// Precondition says that an entity's revision must still be Revision when
// the batch applies; otherwise the batch fails with [CodeConflict] and
// changes nothing. An agent sends one for each entity in its read and write
// set (blueprint §10). Stage A tracks revisions per entity.
type Precondition struct {
	Entity   uuid.UUID
	Revision uint64
}

// Batch is a group of commands applied atomically: all of them, or, if any
// check or any write fails, none, as if the batch never ran.
type Batch struct {
	Author Author
	Label  string // shown in history, such as "move lamp"
	// Tick is the tick before which a play world applies the batch. Zero
	// means the next tick to run. A replay sets it to the recorded tick.
	// It must be zero for an edit world, which does not tick.
	Tick          uint64
	Commands      []Command
	Preconditions []Precondition
}

// BatchID numbers the batches a world's bus accepts, from 1, in the order
// they were accepted.
type BatchID uint64

// FieldChange is one field write a batch made: the field, its class, and
// its value before and after. A batch's changes, applied backwards with
// the Before values, are its inverse; undo, history and world.diff are
// built from them.
type FieldChange struct {
	Field         FieldRef
	Class         PersistenceClass
	Before, After Value
}

// BatchResult reports one batch that was applied or rejected at its apply
// point. Result handlers receive it (see [CommandBus.OnResult]).
type BatchResult struct {
	ID     BatchID
	Author Author
	Label  string
	// Tick is the targeted play-world tick. For immediate and edit-world
	// batches it is the world's next tick (the app's next tick for edit).
	Tick uint64
	// Revision is the world revision after the batch; for a rejected batch,
	// the unchanged revision.
	Revision uint64
	// Changes lists the writes in order. It is the bus's own buffer, valid
	// only during the handler call: copy what you keep. Nil when Err is
	// set.
	Changes []FieldChange
	// Err is nil for an applied batch. Otherwise it carries an [ErrorCode]
	// (read it with [CodeOf]) and the world is as if the batch never ran.
	Err error
}

// CommandTarget is the state a world's command bus changes. The world
// plugin implements it over entity storage (M2); until then tests implement
// it over plain maps. A target reached by a bus must not be changed by
// anything else while a batch applies.
//
// Errors should carry an [ErrorCode] ([CodeNotFound] for a missing entity
// or component); an error without one counts as [CodeInvalid].
type CommandTarget interface {
	// ReadField returns the field's current value.
	ReadField(ref FieldRef) (Value, error)
	// WriteField sets the field. Writing back a value it held before must
	// succeed, unless the target is a [FieldRestorer]: rollback depends on it.
	WriteField(ref FieldRef, v Value) error
	// EntityRevision returns the revision of the entity's last write to an
	// authored or editor field, or 0 if there was none.
	EntityRevision(entity uuid.UUID) (uint64, error)
	// SetEntityRevision sets it. Setting back a revision it held before
	// must succeed.
	SetEntityRevision(entity uuid.UUID, rev uint64) error
}

// FieldRestorer is an optional capability of a CommandTarget whose
// WriteField refuses some of the values a field can hold: a system writes
// fields unchecked.
type FieldRestorer interface {
	// RestoreField puts back a value the field held before. Rollback calls
	// it in place of WriteField.
	RestoreField(ref FieldRef, v Value) error
}

// ReferenceResolver is an optional capability of a CommandTarget. The
// returned kind is "entity" or "asset:<type>". An empty kind means the
// target is unresolved, for instance a reference into an unloaded scene.
// Keep unresolved references intact so an editor can repair missing assets.
type ReferenceResolver interface {
	ReferenceKind(id uuid.UUID) string
}

// MaxBatchCommands is the most commands one batch may hold; a larger batch
// fails with [CodeQuota] (blueprint §15.9).
const MaxBatchCommands = 1 << 16

// span is a range [lo, hi) of a bus buffer.
type span struct{ lo, hi int }

// queuedBatch is an accepted batch waiting for its apply point. Its
// commands and preconditions live in the bus's shared buffers, so queueing
// allocates nothing once the buffers have grown to their working size.
type queuedBatch struct {
	id     BatchID
	tick   uint64
	author Author
	label  string
	cmds   span
	pre    span
}

// revChange is an entity revision a batch changed, for rollback.
type revChange struct {
	entity uuid.UUID
	before uint64
}

// CommandBus is a world's queue of command batches and the one place they
// are applied (blueprint §2, §10). Each [World] has one; get it with
// [World.Commands].
//
// Batches come from outside the simulation: agents, the editor, the
// engine's own tick-stamped changes, replays. [CommandBus.Submit] checks a
// batch against the schema and queues it; it applies at a fixed point:
//
//   - in a play world, at the start of its tick, after the event bus swap
//     and before the FixedUpdate systems, in order of tick and then of
//     submission. Because the point is per tick and not per frame, results
//     do not depend on how ticks group into frames, and a replay that feeds
//     the same batches at the same ticks gets the same state.
//   - in an edit world, which does not tick, at the next frame's safe
//     point.
//
// [CommandBus.Apply] applies a batch at once, between ticks; app.Do thunks
// use it to answer an agent in the same call.
//
// Applying a batch: the schema check runs again, then the preconditions,
// then each command reads the field's value, writes the new one, and
// records the change. An authored or editor write sets the entity's
// revision to the new world revision. If anything fails, the writes and
// revisions are restored in reverse order and the world revision does not
// move: the batch leaves the world as if it never ran. If a restoring write
// fails, the world is torn and the bus panics, per the error policy.
//
// What the schema check enforces: a valid author; at most
// [MaxBatchCommands] commands; a non-nil entity ID; a registered component
// and field; a value of the field's kind, finite, within its range; and a
// field class the world mode accepts (an edit world takes authored and
// editor fields, a play world authored and runtime fields; derived fields
// are never set by commands). A read-only world denies every batch. All
// problems are reported at once.
//
// The steady state allocates nothing: submitting and applying reuse the
// bus's buffers. Only a failure, which builds an error, allocates.
//
// A CommandBus is not synchronized; use it on the goroutine that drives the
// App. Other goroutines go through app.Do.
//
//god3:world
type CommandBus struct {
	world  *World
	target CommandTarget
	queue  []queuedBatch // ordered by (tick, id)
	cmdBuf []Command
	preBuf []Precondition
	// cmdSpare and preSpare receive the compacted buffers in drain; they
	// swap with cmdBuf and preBuf, so compaction allocates nothing once
	// both have grown.
	cmdSpare []Command
	preSpare []Precondition
	changes  []FieldChange
	revs     []revChange
	stamped  map[uuid.UUID]struct{} // the entities of revs once those are many; see revised
	result   BatchResult
	handlers []func(*BatchResult)
	nextID   BatchID
	revision uint64
	applied  uint64
	rejected uint64
	dropped  uint64
	busy     bool // a batch is being applied or reported
}

// SetTarget sets the state the bus changes. The world plugin calls it from
// its world-create hook. A bus without a target rejects every batch at its
// apply point with [CodeInternal].
func (b *CommandBus) SetTarget(t CommandTarget) { b.target = t }

// OnResult adds a handler called with the result of every batch at its
// apply point, applied or rejected, in order. History, the journal, the
// audit log, a replay recorder and the agent API attach here. A handler
// must not submit or apply batches on the same bus.
func (b *CommandBus) OnResult(fn func(*BatchResult)) { b.handlers = append(b.handlers, fn) }

// Revision returns the world revision: the number of batches applied. It
// orders world.diff.
func (b *CommandBus) Revision() uint64 { return b.revision }

// Pending returns the number of batches waiting for their apply point.
func (b *CommandBus) Pending() int { return len(b.queue) }

// Applied returns the number of batches applied so far.
func (b *CommandBus) Applied() uint64 { return b.applied }

// Rejected returns the number of batches that failed at their apply point.
func (b *CommandBus) Rejected() uint64 { return b.rejected }

// Dropped counts queued batches discarded when their world changes epoch.
// A checkpoint restore installs fresh copies of the batches it captured.
func (b *CommandBus) Dropped() uint64 { return b.dropped }

// Submit checks batch against the schema and queues it for its apply point.
// It returns the batch's ID, or an error with an [ErrorCode] if the batch
// is refused now: [CodeInvalid] for a schema problem or a tick that has
// already run, [CodeDenied] for a read-only world, [CodeQuota] for too many
// commands, [CodeNotFound] for a destroyed world. A refused batch gets no
// ID and reaches no handler.
//
// The bus copies the commands; the caller may reuse batch at once.
// Preconditions are checked at the apply point, not here.
func (b *CommandBus) Submit(batch *Batch) (BatchID, error) {
	if err := b.check(batch); err != nil {
		return 0, err
	}
	w := b.world
	tick := batch.Tick
	if w.mode == WorldPlay {
		now := w.Tick()
		if tick == 0 {
			tick = now + 1
		} else if tick <= now {
			return 0, Codef(CodeInvalid, "batch for tick %d submitted at tick %d", tick, now)
		}
	} else if tick != 0 {
		return 0, Codef(CodeInvalid, "edit world %q does not tick; leave Batch.Tick zero", w.name)
	}
	b.nextID++
	q := queuedBatch{
		id:     b.nextID,
		tick:   tick,
		author: batch.Author,
		label:  batch.Label,
		cmds:   span{len(b.cmdBuf), len(b.cmdBuf) + len(batch.Commands)},
		pre:    span{len(b.preBuf), len(b.preBuf) + len(batch.Preconditions)},
	}
	b.cmdBuf = append(b.cmdBuf, batch.Commands...)
	b.preBuf = append(b.preBuf, batch.Preconditions...)
	// Usually the new batch goes last; a batch for a later tick may be
	// overtaken by one for an earlier tick.
	i := len(b.queue)
	for i > 0 && b.queue[i-1].tick > tick {
		i--
	}
	b.queue = slices.Insert(b.queue, i, q)
	return q.id, nil
}

// Apply applies batch at once and returns its ID, or an error with an
// [ErrorCode] if it was refused or failed; on failure the world is as if
// the batch never ran. Result handlers see it either way, unless it was
// refused before it got an ID (see [CommandBus.Submit]).
//
// Apply is for code running between ticks: an app.Do thunk, an editor
// action, a test. Batches queued for the coming tick apply after it. It
// fails with [ErrLifecycle] when called from a system, from a result
// handler, or before Start, and Batch.Tick must be zero.
func (b *CommandBus) Apply(batch *Batch) (BatchID, error) {
	a := b.world.app
	if b.busy || a.state != stateRunning && a.state != stateStarting || a.sched != nil && a.sched.running {
		return 0, &CodedError{Code: CodeInternal, Msg: "CommandBus.Apply called from a system, a result handler, or outside a running app", Err: ErrLifecycle}
	}
	if batch.Tick != 0 {
		return 0, Codef(CodeInvalid, "Apply takes no tick; use Submit")
	}
	if err := b.check(batch); err != nil {
		return 0, err
	}
	b.nextID++
	q := queuedBatch{id: b.nextID, author: batch.Author, label: batch.Label}
	err := b.apply(&q, batch.Commands, batch.Preconditions)
	return q.id, err
}

// check runs the checks that do not depend on world state: everything but
// the preconditions and the writes.
func (b *CommandBus) check(batch *Batch) error {
	w := b.world
	if !w.alive {
		return Codef(CodeNotFound, "world %q has been destroyed", w.name)
	}
	if w.readOnly {
		return Codef(CodeDenied, "world %q is read-only", w.name)
	}
	if len(batch.Commands) > MaxBatchCommands {
		return Codef(CodeQuota, "batch has %d commands; the limit is %d", len(batch.Commands), MaxBatchCommands)
	}
	return b.validate(batch.Author, batch.Commands, batch.Preconditions)
}

// validate checks a batch against the schema and the world mode. It
// allocates only when it finds a problem.
func (b *CommandBus) validate(author Author, cmds []Command, pre []Precondition) error {
	var errs []error
	if author.Kind == AuthorExternal {
		return Codef(CodeDenied, "external is reserved for document replacement")
	}
	if !author.Valid() {
		errs = append(errs, fmt.Errorf("batch has no valid author (%s)", author))
	}
	if len(cmds) == 0 {
		errs = append(errs, errors.New("batch has no commands"))
	}
	reg := &b.world.app.sim.schemas
	mode := b.world.mode
	resolver, _ := b.target.(ReferenceResolver)
	for i := range cmds {
		c := &cmds[i]
		if c.Field.Entity == (uuid.UUID{}) {
			errs = append(errs, &CommandError{Index: i, Field: c.Field, Msg: "nil entity ID"})
			continue
		}
		f, ok := reg.Field(c.Field.Component, c.Field.Field)
		if !ok {
			msg := "unknown field"
			if _, ok := reg.Component(c.Field.Component); !ok {
				msg = "unknown component"
			}
			errs = append(errs, &CommandError{Index: i, Field: c.Field, Msg: msg})
			continue
		}
		if !mode.accepts(f.Class) {
			errs = append(errs, &CommandError{Index: i, Field: c.Field, Msg: fmt.Sprintf("%s field %q cannot be set by commands in a %s world", f.Class, f.Name, mode)})
			continue
		}
		if msg := f.checkValue(c.Value); msg != "" {
			errs = append(errs, &CommandError{Index: i, Field: c.Field, Msg: fmt.Sprintf("field %q: %s", f.Name, msg)})
			continue
		}
		if f.Reference != "" && resolver != nil {
			check := func(v Value, index int) {
				id := v.UUID()
				if id == (uuid.UUID{}) {
					return
				}
				if got := resolver.ReferenceKind(id); got != "" && got != f.Reference {
					name := f.Name
					if index >= 0 {
						name = fmt.Sprintf("%s[%d]", name, index)
					}
					errs = append(errs, &CommandError{Index: i, Field: c.Field, Msg: fmt.Sprintf("field %q requires %s, got %s (%s)", name, f.Reference, got, id)})
				}
			}
			if f.Kind == KindArray {
				for j, v := range c.Value.Array().entry().values {
					check(v, j)
				}
			} else {
				check(c.Value, -1)
			}
		}
	}
	for i := range pre {
		if pre[i].Entity == (uuid.UUID{}) {
			errs = append(errs, fmt.Errorf("precondition %d: nil entity ID", i))
		}
	}
	if errs != nil {
		return &CodedError{Code: CodeInvalid, Msg: "batch rejected", Err: errors.Join(errs...)}
	}
	return nil
}

// CommandError describes the command at Index in its batch that failed.
type CommandError struct {
	Index int
	Field FieldRef
	Msg   string
	Err   error // the target's error, if it came from one
}

// Error names the command and the problem.
func (e *CommandError) Error() string {
	s := fmt.Sprintf("command %d (%s): %s", e.Index, e.Field, e.Msg)
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

// Unwrap returns the target's error.
func (e *CommandError) Unwrap() error { return e.Err }

// drain applies every queued batch due at tick: all of them when all is
// set (an edit world at its safe point).
func (b *CommandBus) drain(tick uint64, all bool) {
	n := 0
	for n < len(b.queue) && (all || b.queue[n].tick <= tick) {
		q := &b.queue[n]
		// The error is reported to the handlers; nobody is waiting for it.
		_ = b.apply(q, b.cmdBuf[q.cmds.lo:q.cmds.hi], b.preBuf[q.pre.lo:q.pre.hi])
		n++
	}
	if n == 0 {
		return
	}
	b.queue = slices.Delete(b.queue, 0, n)
	if len(b.queue) == 0 {
		b.cmdBuf, b.preBuf = b.cmdBuf[:0], b.preBuf[:0]
		return
	}
	// Compact the shared buffers so they do not grow while batches for
	// later ticks wait. The queue is in tick order but the buffers are in
	// submission order, so compacting in place could overwrite a waiting
	// batch's commands before they are moved: copy into the spare
	// buffers instead, then swap.
	cmds, pres := b.cmdSpare[:0], b.preSpare[:0]
	for i := range b.queue {
		q := &b.queue[i]
		ci, pi := len(cmds), len(pres)
		cmds = append(cmds, b.cmdBuf[q.cmds.lo:q.cmds.hi]...)
		pres = append(pres, b.preBuf[q.pre.lo:q.pre.hi]...)
		q.cmds = span{ci, len(cmds)}
		q.pre = span{pi, len(pres)}
	}
	clear(b.cmdBuf) // drop references held by applied commands
	clear(b.preBuf)
	b.cmdSpare, b.preSpare = b.cmdBuf[:0], b.preBuf[:0]
	b.cmdBuf, b.preBuf = cmds, pres
}

// CheckReplacement ensures a whole-document change can run between ticks.
// Validate the replacement separately before publishing any files.
func (b *CommandBus) CheckReplacement() error {
	w := b.world
	a := w.app
	if !w.alive || b.busy || a.state != stateRunning || a.sched != nil && a.sched.running {
		return ErrLifecycle
	}
	if w.mode != WorldEdit || w.readOnly {
		return Codef(CodeDenied, "external reload requires a writable edit world")
	}
	if b.Pending() != 0 {
		return Codef(CodeConflict, "pending commands must drain before external reload")
	}
	return nil
}

// ReplaceDocument commits a previously validated edit-world replacement
// in one batch. install runs at the same safe point as Apply and must be
// infallible. It assigns the supplied revision to all replacement entities.
// The new epoch invalidates queued world operations. Observers receiving
// AuthorExternal must refresh their snapshots instead of applying deltas.
func (b *CommandBus) ReplaceDocument(install func(revision uint64)) error {
	if install == nil {
		return Codef(CodeInvalid, "missing document replacement")
	}
	if err := b.CheckReplacement(); err != nil {
		return err
	}
	b.busy = true
	defer func() { b.busy = false }()
	b.world.app.sim.callbacks++
	defer func() { b.world.app.sim.callbacks-- }()
	install(b.revision + 1)
	b.world.Restarted()
	b.nextID++
	b.revision++
	b.applied++
	r := &b.result
	*r = BatchResult{ID: b.nextID, Author: Author{Kind: AuthorExternal}, Label: "Reload external document", Tick: b.world.app.frame.clock.tick + 1, Revision: b.revision}
	for _, h := range b.handlers {
		h(r)
	}
	return nil
}

// apply applies one batch atomically and reports it to the handlers.
func (b *CommandBus) apply(q *queuedBatch, cmds []Command, pre []Precondition) error {
	b.busy = true
	defer func() { b.busy = false }()
	b.world.app.sim.callbacks++
	defer func() { b.world.app.sim.callbacks-- }()
	err := b.applyAtomic(cmds, pre)
	tick := q.tick
	if tick == 0 {
		tick = b.world.Tick() + 1
	}
	r := &b.result
	*r = BatchResult{
		ID:       q.id,
		Author:   q.author,
		Label:    q.label,
		Tick:     tick,
		Revision: b.revision,
		Err:      err,
	}
	if err == nil {
		b.applied++
		r.Changes = b.changes
	} else {
		b.rejected++
	}
	for _, h := range b.handlers {
		h(r)
	}
	r.Changes = nil
	return err
}

// applyAtomic applies the commands, or none of them.
func (b *CommandBus) applyAtomic(cmds []Command, pre []Precondition) error {
	b.changes, b.revs = b.changes[:0], b.revs[:0]
	// The schema may have changed since Submit only if a plugin registered
	// a schema late; the check is cheap, so it runs again on the one path
	// that changes state.
	if err := b.validate(Author{Kind: AuthorEngine}, cmds, pre); err != nil {
		return err
	}
	t := b.target
	if t == nil {
		return Codef(CodeInternal, "world %q has no command target", b.world.name)
	}
	for i := range pre {
		rev, err := t.EntityRevision(pre[i].Entity)
		if err != nil {
			return targetError(i, FieldRef{Entity: pre[i].Entity}, "precondition", err)
		}
		if rev != pre[i].Revision {
			return Codef(CodeConflict, "precondition %d: entity %s is at revision %d, not %d", i, pre[i].Entity, rev, pre[i].Revision)
		}
	}
	rev := b.revision + 1
	reg := &b.world.app.sim.schemas
	for i := range cmds {
		c := &cmds[i]
		f, _ := reg.Field(c.Field.Component, c.Field.Field) // validated above
		before, err := t.ReadField(c.Field)
		if err == nil {
			err = t.WriteField(c.Field, c.Value)
		}
		if err != nil {
			b.rollback()
			return targetError(i, c.Field, "write", err)
		}
		b.changes = append(b.changes, FieldChange{Field: c.Field, Class: f.Class, Before: before, After: c.Value})
		if f.Class.Revisioned() && !b.revised(c.Field.Entity) {
			old, err := t.EntityRevision(c.Field.Entity)
			if err == nil {
				err = t.SetEntityRevision(c.Field.Entity, rev)
			}
			if err != nil {
				b.rollback()
				return targetError(i, c.Field, "revision", err)
			}
			b.addRev(revChange{entity: c.Field.Entity, before: old})
		}
	}
	b.revision = rev
	return nil
}

// scanRevs is how many revisions are searched one by one. Most batches touch
// few entities, where that beats a map.
const scanRevs = 32

// revised reports whether the batch being applied has already set e's
// revision.
func (b *CommandBus) revised(e uuid.UUID) bool {
	if len(b.revs) > scanRevs {
		_, ok := b.stamped[e]
		return ok
	}
	return slices.ContainsFunc(b.revs, func(r revChange) bool { return r.entity == e })
}

// addRev records a revision the batch being applied has set.
func (b *CommandBus) addRev(r revChange) {
	b.revs = append(b.revs, r)
	switch n := len(b.revs); {
	case n == scanRevs+1:
		if b.stamped == nil {
			b.stamped = make(map[uuid.UUID]struct{})
		}
		clear(b.stamped) // of an earlier batch
		for i := range b.revs {
			b.stamped[b.revs[i].entity] = struct{}{}
		}
	case n > scanRevs:
		b.stamped[r.entity] = struct{}{}
	}
}

// rollback restores every field and revision the batch changed, newest
// first. A restore that fails leaves a torn world, which must not run on.
func (b *CommandBus) rollback() {
	t := b.target
	for i := len(b.revs) - 1; i >= 0; i-- {
		if err := t.SetEntityRevision(b.revs[i].entity, b.revs[i].before); err != nil {
			panic(fmt.Sprintf("core: world %q is torn: restoring the revision of %s failed: %v", b.world.name, b.revs[i].entity, err))
		}
	}
	restore := t.WriteField
	if r, ok := t.(FieldRestorer); ok {
		restore = r.RestoreField
	}
	for i := len(b.changes) - 1; i >= 0; i-- {
		c := &b.changes[i]
		if err := restore(c.Field, c.Before); err != nil {
			panic(fmt.Sprintf("core: world %q is torn: restoring %s failed: %v", b.world.name, c.Field, err))
		}
	}
	b.changes, b.revs = b.changes[:0], b.revs[:0]
}

// targetError wraps an error from the target with the failing command and
// a code: the target's own, or CodeInvalid.
func targetError(i int, ref FieldRef, what string, err error) error {
	code := CodeInvalid
	if ce, ok := errors.AsType[*CodedError](err); ok {
		code = ce.Code
	}
	return &CodedError{Code: code, Msg: "batch failed and was rolled back", Err: &CommandError{Index: i, Field: ref, Msg: what + " failed", Err: err}}
}
