//go:build agentapi

package agentapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// maxNameLen caps entity names in commands.
const maxNameLen = 128

// cmdBatch serves cmd.batch: all or nothing, one attributed step.
//
// Order of application: the structural commands (spawn, add, remove,
// reparent, despawn) apply first, in batch order; then every field write
// (set commands, and the values of spawn and add) applies as one command
// bus batch, in batch order. A set on an entity or component the batch
// removes therefore fails, and the whole batch with it. If anything fails,
// the structural changes are undone and the world is as before. On an open
// document the whole batch is one step of its history.
func (p *Plugin) cmdBatch(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.BatchParams](params)
	if err != nil {
		return nil, err
	}
	s := c.sess
	if len(prm.Commands) == 0 {
		return nil, errorf(core.CodeInvalid, "a batch needs at least one command")
	}
	if len(prm.Commands) > p.limits.MaxBatchCommands {
		return nil, errorf(core.CodeQuota, "the batch has %d commands; the limit is %d: split it", len(prm.Commands), p.limits.MaxBatchCommands)
	}
	if len(prm.Label) > 200 || len(prm.IdempotencyKey) > 200 {
		return nil, errorf(core.CodeInvalid, "label and idempotency_key are at most 200 bytes")
	}
	kind, _, _ := agent.ParseWorld(prm.World)
	if kind == agent.WorldEdit {
		if err := p.lease(s, prm.World); err != nil {
			return nil, err
		}
	}

	var payload [32]byte
	if prm.IdempotencyKey != "" && !prm.DryRun {
		b, _ := json.Marshal(prm) // canonical: struct order, sorted map keys
		payload = sha256.Sum256(b)
		stored, err := p.idemLookup(s.agentID, prm.IdempotencyKey, payload)
		if err != nil {
			return nil, err
		}
		if stored != nil {
			var res agent.BatchResult
			if err := json.Unmarshal(stored, &res); err != nil {
				return nil, errorf(core.CodeInternal, "stored batch result is corrupt")
			}
			res.Replayed = true
			return &res, nil
		}
	}

	if err := p.expandInstances(ctx, &prm); err != nil {
		return nil, err
	}
	now := p.now()
	spawns := 0
	for i := range prm.Commands {
		if prm.Commands[i].Op == agent.OpSpawn {
			spawns++
		}
	}
	if int64(spawns) > p.batchEntityLimit() {
		return nil, errorf(core.CodeQuota, "batch creates %d entities, limit %d", spawns, p.batchEntityLimit())
	}
	if !prm.DryRun {
		// Check both buckets before taking from either.
		if err := s.commands.check(int64(len(prm.Commands)), now, "commands"); err != nil {
			return nil, err
		}
		if err := s.entities.check(int64(spawns), now, "created entities"); err != nil {
			return nil, err
		}
		_ = s.commands.take(int64(len(prm.Commands)), now, "commands")
		_ = s.entities.take(int64(spawns), now, "created entities")
	}

	res := &agent.BatchResult{}
	err = p.do(ctx, func() error {
		if err := p.writeCheck(s, prm.World); err != nil {
			return err
		}
		w, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		if kind == agent.WorldWorkspace && ws.owner != s.id {
			// Its owner may merge it under its own name and edit scope.
			return errorf(core.CodeDenied, "workspace %s belongs to another session", prm.World)
		}
		res.Revision = ws.rev
		before := ws.rev
		if err := p.applyBatch(w, ws, s.author(), &prm, res); err != nil {
			if ae, ok := err.(*apiError); ok {
				ae.rev = ws.rev
			}
			return err
		}
		p.noteEdits(s, w.Name(), ws, before)
		res.Revision = ws.rev
		return nil
	})
	if err != nil {
		return nil, err
	}
	if prm.IdempotencyKey != "" && !prm.DryRun {
		if raw, err := json.Marshal(res); err == nil {
			p.idemStore(s.agentID, prm.IdempotencyKey, payload, raw)
		}
	}
	return res, nil
}

// structOp is one structural command, compiled.
type structOp struct {
	index  int
	op     string
	entity uuid.UUID
	parent uuid.UUID
	name   string
	comps  []core.ComponentID // spawn: in name order
	comp   core.ComponentID   // add, remove
	// keepWorld: a reparent that keeps the world placement.
	keepWorld bool
}

// compiled is a batch checked against the schema.
type compiled struct {
	structural []structOp
	sets       []core.Command
	arrays     map[int]*arrayInput // by index in sets, until materialized
	spawned    int
	despawned  int
}

// compile checks every command against the schema and returns every
// problem at once (conventions E4).
func compile(ws *worldState, mode core.WorldMode, cmds []agent.BatchCommand) (*compiled, error) {
	out := &compiled{}
	// Structural edits precede every field write. Account for all spawns,
	// including forward references, without touching the live store.
	var spawns map[uuid.UUID]bool
	resolver, _ := ws.ents.(core.ReferenceResolver)
	referenceKind := func(id uuid.UUID, want string) string {
		if id == (uuid.UUID{}) {
			return ""
		}
		if want != "entity" {
			if spawns == nil {
				spawns = make(map[uuid.UUID]bool)
				for i := range cmds {
					if cmds[i].Op == agent.OpSpawn {
						spawns[cmds[i].Entity] = true
					}
				}
			}
			if spawns[id] {
				return "entity"
			}
		}
		if resolver != nil {
			return resolver.ReferenceKind(id)
		}
		if ws.ents.Has(id) {
			return "entity"
		}
		return ""
	}
	var problems []string
	bad := func(i int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("command %d: %s", i, fmt.Sprintf(format, args...)))
	}
	component := func(i int, name string) *core.ComponentSchema {
		s, ok := ws.reg.ComponentByName(name)
		if !ok {
			bad(i, "unknown component %q; see schema.components", name)
			return nil
		}
		if propertyComponent(s.ID) {
			bad(i, "%s", propertyError(s.ID).(*core.CodedError).Msg)
			return nil
		}
		return s
	}
	set := func(i int, e uuid.UUID, s *core.ComponentSchema, field string, raw json.RawMessage) {
		idx := slices.IndexFunc(s.Fields, func(f core.FieldSchema) bool { return f.Name == field })
		if idx < 0 {
			bad(i, "component %q has no field %q", s.Name, field)
			return
		}
		f := &s.Fields[idx]
		if f.Kind == core.KindArray {
			if msg := checkClass(f, mode); msg != "" {
				bad(i, "%s", msg)
				return
			}
			a, err := decodeArray(f, raw)
			if err != nil {
				bad(i, "field %s.%s: %v", s.Name, field, err)
				return
			}
			if f.Reference != "" {
				for j, v := range a.items {
					id := v.UUID()
					if got := referenceKind(id, f.Reference); got != "" && got != f.Reference {
						bad(i, "field %s.%s[%d] requires %s, got %s (%s)", s.Name, field, j, f.Reference, got, id)
						return
					}
				}
			}
			if out.arrays == nil {
				out.arrays = make(map[int]*arrayInput)
			}
			out.arrays[len(out.sets)] = a
			out.sets = append(out.sets, core.SetField(e, s.ID, f.ID, core.Value{}))
			return
		}
		v, err := decodeValue(f.Kind, raw)
		if err != nil {
			bad(i, "field %s.%s: %v", s.Name, field, err)
			return
		}
		if msg := checkValue(f, mode, v); msg != "" {
			bad(i, "%s", msg)
			return
		}
		if f.Reference != "" {
			id := v.UUID()
			if got := referenceKind(id, f.Reference); got != "" && got != f.Reference {
				bad(i, "field %s.%s requires %s, got %s (%s)", s.Name, field, f.Reference, got, id)
				return
			}
		}
		out.sets = append(out.sets, core.SetField(e, s.ID, f.ID, v))
	}
	values := func(i int, e uuid.UUID, s *core.ComponentSchema, vals map[string]json.RawMessage) {
		for _, field := range sortedKeys(vals) {
			set(i, e, s, field, vals[field])
		}
	}
	for i := range cmds {
		cmd := &cmds[i]
		if cmd.Entity == (uuid.UUID{}) {
			bad(i, "entity is the nil UUID")
			continue
		}
		op := structOp{index: i, op: cmd.Op, entity: cmd.Entity}
		if cmd.KeepWorld && cmd.Op != agent.OpReparent {
			bad(i, "keep_world applies only to reparent")
		}
		if cmd.Op == agent.OpSpawn || cmd.Op == agent.OpReparent {
			if got := referenceKind(cmd.Parent, "entity"); got != "" && got != "entity" {
				bad(i, "parent requires entity, got %s (%s)", got, cmd.Parent)
			}
		}
		switch cmd.Op {
		case agent.OpSpawn:
			if len(cmd.Name) > maxNameLen {
				bad(i, "name is longer than %d bytes", maxNameLen)
			}
			op.parent, op.name = cmd.Parent, cmd.Name
			out.structural = append(out.structural, op)
			n := len(out.structural) - 1
			for _, name := range sortedKeys(cmd.Components) {
				if s := component(i, name); s != nil {
					out.structural[n].comps = append(out.structural[n].comps, s.ID)
					values(i, cmd.Entity, s, cmd.Components[name])
				}
			}
			out.spawned++
		case agent.OpDespawn:
			out.structural = append(out.structural, op)
			out.despawned++
		case agent.OpReparent:
			op.parent, op.keepWorld = cmd.Parent, cmd.KeepWorld
			if op.parent == cmd.Entity {
				bad(i, "an entity cannot be its own parent")
			}
			out.structural = append(out.structural, op)
		case agent.OpAdd, agent.OpRemove:
			s := component(i, cmd.Component)
			if s == nil {
				continue
			}
			op.comp = s.ID
			out.structural = append(out.structural, op)
			if cmd.Op == agent.OpAdd {
				values(i, cmd.Entity, s, cmd.Values)
			} else if len(cmd.Values) > 0 {
				bad(i, "remove takes no values")
			}
		case agent.OpSet:
			if s := component(i, cmd.Component); s != nil {
				set(i, cmd.Entity, s, cmd.Field, cmd.Value)
			}
		default:
			bad(i, "unknown op %q: use spawn, instance, despawn, set, add, remove or reparent", cmd.Op)
		}
	}
	if problems != nil {
		return nil, &apiError{code: core.CodeInvalid, msg: fmt.Sprintf("the batch was rejected: %d problems", len(problems)), details: problems}
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// applyBatch runs on the App goroutine: compile, check the preconditions,
// apply the structural commands with an undo log, then the field writes
// through the command bus. On failure everything is undone.
func (p *Plugin) applyBatch(w *core.World, ws *worldState, author core.Author, prm *agent.BatchParams, res *agent.BatchResult) error {
	comp, err := compile(ws, w.Mode(), prm.Commands)
	if err != nil {
		return err
	}
	if w.ReadOnly() {
		return errorf(core.CodeDenied, "world %q is read-only", w.Name())
	}
	for i, pc := range prm.Preconditions {
		rev, err := ws.ents.EntityRevision(pc.Entity)
		if err != nil {
			return errorf(core.CodeNotFound, "precondition %d: entity %s does not exist", i, pc.Entity)
		}
		if rev != pc.Rev {
			return errorf(core.CodeConflict, "precondition %d: entity %s is at revision %d, not %d: re-read and rebuild the batch", i, pc.Entity, rev, pc.Rev)
		}
	}
	if err := p.planGate(ws, comp, prm, res); err != nil { // plan.go
		return err
	}

	ws.pending = ws.pending[:0]
	edit := structEdit{ws: ws, rev: ws.rev + 1, sets: comp.sets, warnings: res.Warnings, kept: map[uuid.UUID]world.Transform{}}
	rollback := func() {
		for i := len(edit.undo) - 1; i >= 0; i-- {
			if err := edit.undo[i](); err != nil {
				panic(fmt.Sprintf("agentapi: world %q is torn: undoing a structural command failed: %v", w.Name(), err))
			}
		}
		ws.pending = ws.pending[:0]
	}
	for _, op := range comp.structural {
		if err := edit.apply(op); err != nil {
			rollback()
			return wrapCommand(op.index, err)
		}
	}
	comp.sets, res.Warnings = edit.sets, edit.warnings

	if len(comp.sets) > core.MaxBatchCommands {
		rollback()
		return errorf(core.CodeQuota, "batch exceeds %d field writes", core.MaxBatchCommands)
	}
	res.Spawned, res.Despawned, res.Fields = comp.spawned, comp.despawned, len(comp.sets)
	if prm.DryRun {
		diff := slices.Clone(ws.pending)
		for i, cmd := range comp.sets {
			ch := agent.Change{Op: agent.OpSet, Entity: cmd.Field.Entity}
			if a := comp.arrays[i]; a != nil {
				ch.After = a.encode()
			} else {
				ch.After = encodeValue(cmd.Value)
			}
			ch.Component, ch.Field = ws.names(cmd.Field.Component, cmd.Field.Field)
			before, err := ws.ents.ReadField(cmd.Field)
			if err != nil {
				rollback()
				return wrapCommand(-1, err)
			}
			ch.Before = encodeValue(before)
			diff = append(diff, ch)
		}
		rollback()
		res.DryRun, res.Diff = true, diff
		return nil
	}

	// Materialize in command order only after preflight and structural edits.
	if len(comp.arrays) > 0 {
		// Even a late missing component must not retain an earlier array.
		for _, cmd := range comp.sets {
			if _, err := ws.ents.ReadField(cmd.Field); err != nil {
				rollback()
				return wrapCommand(-1, err)
			}
		}
		for i := range comp.sets {
			if a := comp.arrays[i]; a != nil {
				v, err := a.value()
				if err != nil {
					rollback()
					return err
				}
				comp.sets[i].Value = v
			}
		}
	}
	ws.author, ws.label = author, prm.Label
	if d, open := document.Of(w); open {
		step := document.Batch{Label: prm.Label, Commands: comp.sets}
		if len(comp.structural) > 0 {
			if step.Put, step.Remove, err = ws.structure(d, comp.structural, edit.despawned); err != nil {
				rollback()
				return apiErr(err)
			}
			// The document makes the change itself, as a step of its
			// history: hand it the world as it was.
			pending := slices.Clone(ws.pending)
			rollback()
			ws.pending = pending
			step.Remove = slices.DeleteFunc(step.Remove, func(id uuid.UUID) bool { return !ws.ents.Has(id) })
		}
		before := ws.rev
		// A batch that only spawned what it despawned again is no step.
		if len(step.Put)+len(step.Remove)+len(step.Commands) > 0 {
			if res.Undo, err = p.editDocument(d, author, step); err != nil {
				ws.pending = ws.pending[:0]
				return err
			}
		}
		if ws.rev == before { // a pure removal writes no field
			ws.commit(author, prm.Label)
		}
	} else if len(comp.sets) > 0 {
		before := ws.rev
		if _, err := w.Commands().Apply(&core.Batch{Author: author, Label: prm.Label, Commands: comp.sets}); err != nil {
			rollback()
			return err
		}
		if ws.rev == before { // the result handler did not run: cannot happen
			ws.commit(author, prm.Label)
		}
	} else {
		ws.commit(author, prm.Label)
	}
	res.Applied, res.Batch = true, ws.rev
	ws.noteShear(comp.structural, res.Warnings, ws.rev)
	if w.Mode() == core.WorldPlay {
		res.Tick = w.Tick() + 1
	}
	kind, _, _ := agent.ParseWorld(w.Name())
	res.Ephemeral = kind == agent.WorldPIE
	return nil
}

// structure returns what ops, already applied to d's world, made of the
// entities they touched: those to put in the document and those to take
// out.
func (ws *worldState) structure(d *document.Document, ops []structOp, despawned []uuid.UUID) (put []world.SceneEntity, out []uuid.UUID, err error) {
	ids := slices.Clone(despawned)
	for _, op := range ops {
		ids = append(ids, op.entity)
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	var kept []uuid.UUID
	for _, id := range slices.Compact(ids) {
		if ws.ents.Has(id) {
			kept = append(kept, id)
		} else {
			out = append(out, id)
		}
	}
	put, err = d.Capture(kept)
	return put, out, err
}

// editDocument applies step to an open document as one step of its
// history: attributed, journaled, saved with the document and taken back
// by history.undo, which takes the revision it returns.
func (p *Plugin) editDocument(d *document.Document, author core.Author, step document.Batch) (uint64, error) {
	p.mu.Lock()
	var agentID string
	if s := p.sessions[author.ID]; s != nil {
		agentID = s.agentID
	}
	p.mu.Unlock()
	if agentID == "" {
		return 0, errorf(core.CodeDenied, "the session is closed")
	}
	// cmdBatch keeps the caller's idempotency key itself.
	step.AgentID, step.SessionID = agentID, author.ID
	r, err := d.ApplyBatch(step)
	if err != nil && r.Revision == 0 {
		return 0, apiErr(err)
	}
	if err != nil {
		// The step took effect; the journal writes it again later.
		p.log.Error("agentapi: journaling a batch", "world", d.World().Name(), "err", err)
	}
	return r.Revision, nil
}

// wrapCommand names the failing command in a store error, keeping its
// code.
func wrapCommand(i int, err error) error {
	code := core.CodeOf(err)
	if code == core.CodeInternal {
		code = core.CodeInvalid
	}
	msg := err.Error()
	if ce, ok := err.(*core.CodedError); ok {
		msg = ce.Msg
	}
	if i >= 0 {
		msg = fmt.Sprintf("command %d: %s", i, msg)
	}
	return &apiError{code: code, msg: msg + "; the batch was rolled back"}
}

// structEdit applies the structural commands of one batch.
type structEdit struct {
	ws        *worldState
	rev       uint64         // of the entities it spawns
	undo      []func() error // run backwards, it takes everything back
	despawned []uuid.UUID    // everything the despawns removed
	below     family         // set by the first despawn, kept up to date since
	// A keep_world reparent adds its transform writes to sets, its new
	// transform to kept and its warnings to warnings.
	sets     []core.Command
	kept     map[uuid.UUID]world.Transform
	warnings []agent.Warning
}

// apply applies one structural command and records its undo and its change.
func (b *structEdit) apply(op structOp) error {
	ws, undo := b.ws, &b.undo
	e := ws.ents
	change := agent.Change{Op: op.op, Entity: op.entity}
	switch op.op {
	case agent.OpSpawn:
		if err := e.Spawn(op.entity, op.parent, op.name, b.rev); err != nil {
			return err
		}
		// Despawn undoes every component, including those the store
		// creates and removes together with world.transform.
		*undo = append(*undo, func() error { return e.Despawn(op.entity) })
		b.below.hang(op.entity, op.parent)
		for _, c := range op.comps {
			if err := e.AddComponent(op.entity, c); err != nil {
				return err
			}
		}
		change.Parent = op.parent
	case agent.OpDespawn:
		if !e.Has(op.entity) {
			return core.Codef(core.CodeNotFound, "entity %s does not exist", op.entity)
		}
		if b.below == nil {
			b.below = familyOf(e)
		}
		for _, id := range b.below.subtree(op.entity) { // deepest first
			if len(b.below[id]) > 0 { // a parent cycle
				return core.Codef(core.CodeInvalid, "entity %s still has children", id)
			}
			parent := parentLink(e, id)
			snap, err := ws.snapshot(id)
			if err != nil {
				return err
			}
			if err := e.Despawn(id); err != nil {
				return err
			}
			*undo = append(*undo, func() error { return ws.restore(snap) })
			b.below.unhang(id, parent)
			b.despawned = append(b.despawned, id)
		}
	case agent.OpAdd, agent.OpRemove:
		var restoreGlobal func() error
		if _, ok := e.(*storeEntities); ok && op.comp == world.TransformComponentID {
			// The store implicitly mutates the global transform as well.
			// Restore its exact prior state after undoing the local one.
			const global = world.GlobalTransformComponentID
			if slices.Contains(e.Components(op.entity), global) {
				values, err := ws.fieldValues(op.entity, global)
				if err != nil {
					return err
				}
				restoreGlobal = func() error { return ws.restoreComponent(op.entity, global, values) }
			} else if op.op == agent.OpRemove {
				restoreGlobal = func() error { return e.RemoveComponent(op.entity, global) }
			}
		}
		var revert func() error
		if op.op == agent.OpAdd {
			if err := e.AddComponent(op.entity, op.comp); err != nil {
				return err
			}
			revert = func() error { return e.RemoveComponent(op.entity, op.comp) }
		} else {
			if !slices.Contains(e.Components(op.entity), op.comp) {
				return core.Codef(core.CodeNotFound, "entity %s has no component %d", op.entity, op.comp)
			}
			vals, err := ws.fieldValues(op.entity, op.comp)
			if err != nil {
				return err
			}
			if err := e.RemoveComponent(op.entity, op.comp); err != nil {
				return err
			}
			revert = func() error { return ws.restoreComponent(op.entity, op.comp, vals) }
		}
		if restoreGlobal != nil {
			*undo = append(*undo, restoreGlobal)
		}
		*undo = append(*undo, revert)
		change.Component, _ = ws.names(op.comp, 0)
	case agent.OpReparent:
		if !e.Has(op.entity) {
			return core.Codef(core.CodeNotFound, "entity %s does not exist", op.entity)
		}
		for a, n := op.parent, 0; a != (uuid.UUID{}); a, n = e.Parent(a), n+1 {
			if !e.Has(a) {
				return core.Codef(core.CodeNotFound, "parent %s does not exist", a)
			}
			// A scene can hold a cycle that this entity is not on.
			if a == op.entity || n > e.Len() {
				return core.Codef(core.CodeInvalid, "reparenting %s under %s would make a cycle", op.entity, op.parent)
			}
		}
		if op.keepWorld {
			writes, warnings, err := keepWorld(e, op.entity, op.parent, b.kept)
			if err != nil {
				return err
			}
			b.sets, b.warnings = append(b.sets, writes...), append(b.warnings, warnings...)
		}
		old, link := e.Parent(op.entity), parentLink(e, op.entity)
		back := func() error { return e.SetParent(op.entity, old) }
		if a, ok := e.(*storeEntities); ok {
			props := a.properties(op.entity)
			back = func() error { return a.restoreProperties(op.entity, props) }
		}
		if err := e.SetParent(op.entity, op.parent); err != nil {
			return err
		}
		*undo = append(*undo, back)
		b.below.unhang(op.entity, link)
		b.below.hang(op.entity, op.parent)
		change.Parent = op.parent
	}
	ws.pending = append(ws.pending, change)
	return nil
}

// family lists the children of every entity, in ascending UUID order. It
// spares a batch of despawns a look at the whole world for each of them.
type family map[uuid.UUID][]uuid.UUID

func familyOf(e Entities) family {
	f := family{}
	e.Each(func(id uuid.UUID) bool {
		if p := parentLink(e, id); p != (uuid.UUID{}) {
			f[p] = append(f[p], id)
		}
		return true
	})
	return f
}

// parentLink returns the parent id links to. Unlike [Entities.Parent] it
// includes a missing one, since the batch may spawn that ID.
func parentLink(e Entities, id uuid.UUID) uuid.UUID {
	if a, ok := e.(*storeEntities); ok {
		return a.parentLink(id)
	}
	return e.Parent(id)
}

// hang puts id under parent. A nil family stays empty.
func (f family) hang(id, parent uuid.UUID) {
	if f == nil || parent == (uuid.UUID{}) {
		return
	}
	if i, found := slices.BinarySearchFunc(f[parent], id, uuid.UUID.Compare); !found {
		f[parent] = slices.Insert(f[parent], i, id)
	}
}

// unhang takes id from under parent.
func (f family) unhang(id, parent uuid.UUID) {
	if i, found := slices.BinarySearchFunc(f[parent], id, uuid.UUID.Compare); found {
		f[parent] = slices.Delete(f[parent], i, i+1)
	}
}

// subtree returns root and its descendants, deepest first.
func (f family) subtree(root uuid.UUID) []uuid.UUID {
	order := []uuid.UUID{root}
	seen := map[uuid.UUID]bool{root: true} // a scene can hold a parent cycle
	for i := 0; i < len(order); i++ {
		for _, id := range f[order[i]] {
			if !seen[id] {
				seen[id] = true
				order = append(order, id)
			}
		}
	}
	slices.Reverse(order)
	return order
}

// entitySnapshot is everything needed to restore a despawned entity.
type entitySnapshot struct {
	id, parent uuid.UUID
	name       string
	props      properties // of a world store, in place of parent and name
	rev        uint64
	comps      []core.ComponentID
	values     [][]core.Value
}

func (ws *worldState) snapshot(id uuid.UUID) (*entitySnapshot, error) {
	rev, err := ws.ents.EntityRevision(id)
	if err != nil {
		return nil, err
	}
	s := &entitySnapshot{id: id, parent: ws.ents.Parent(id), name: ws.ents.Name(id), rev: rev, comps: ws.ents.Components(id)}
	if a, ok := ws.ents.(*storeEntities); ok {
		s.parent, s.name, s.props = uuid.UUID{}, "", a.properties(id)
	}
	for _, c := range s.comps {
		vals, err := ws.fieldValues(id, c)
		if err != nil {
			return nil, err
		}
		s.values = append(s.values, vals)
	}
	return s, nil
}

func (ws *worldState) restore(s *entitySnapshot) error {
	if err := ws.ents.Spawn(s.id, s.parent, s.name, s.rev); err != nil {
		return err
	}
	if a, ok := ws.ents.(*storeEntities); ok {
		if err := a.restoreProperties(s.id, s.props); err != nil {
			return err
		}
	}
	for i, c := range s.comps {
		if err := ws.restoreComponent(s.id, c, s.values[i]); err != nil {
			return err
		}
	}
	return ws.ents.SetEntityRevision(s.id, s.rev)
}

// fieldValues reads every field of a component, in schema order.
func (ws *worldState) fieldValues(id uuid.UUID, c core.ComponentID) ([]core.Value, error) {
	s, ok := ws.reg.Component(c)
	if !ok {
		return nil, core.Codef(core.CodeInvalid, "unknown component %d", c)
	}
	vals := make([]core.Value, len(s.Fields))
	for i := range s.Fields {
		v, err := ws.ents.ReadField(core.FieldRef{Entity: id, Component: c, Field: s.Fields[i].ID})
		if err != nil {
			return nil, err
		}
		vals[i] = v
	}
	return vals, nil
}

// restoreComponent puts a component back with its values, for undo. A
// store may add some components along with others (the world store adds
// world.global_transform with world.transform), so one the entity already
// has is not added again; its values are still restored.
func (ws *worldState) restoreComponent(id uuid.UUID, c core.ComponentID, vals []core.Value) error {
	if !slices.Contains(ws.ents.Components(id), c) {
		if err := ws.ents.AddComponent(id, c); err != nil {
			return err
		}
	}
	s, _ := ws.reg.Component(c)
	restore := ws.ents.WriteField
	if r, ok := ws.ents.(core.FieldRestorer); ok {
		restore = r.RestoreField
	}
	for i := range s.Fields {
		if err := restore(core.FieldRef{Entity: id, Component: c, Field: s.Fields[i].ID}, vals[i]); err != nil {
			return err
		}
	}
	return nil
}
