package document

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Steps that add, take out or rebuild whole entities, alone or together
// with field writes. The journal holds such a step as the entities before
// and after it (record.Replaced and record.Entities) plus the writes to
// other entities, so undo, redo and recovery never rerun the commands.

// Capture returns the entities ids as their scene would save them, in ID
// order, with the components plugins unknown to the editor own. It fails
// for an entity the document does not hold and for a prefab's member.
func (d *Document) Capture(ids []uuid.UUID) ([]world.SceneEntity, error) {
	sc, err := d.capture(ids)
	if err != nil {
		return nil, err
	}
	return sc.Entities, nil
}

func (d *Document) capture(ids []uuid.UUID) (*world.Scene, error) {
	st, _ := world.StoreOf(d.w)
	types := st.Types()
	sc := &world.Scene{}
	for _, id := range ids {
		e, ok := st.Lookup(id)
		if !ok {
			return nil, core.Codef(core.CodeNotFound, "entity %s does not exist", id)
		}
		if d.IsInstance(id) {
			return nil, core.Codef(core.CodeInvalid, "entity %s belongs to a prefab instance: edit the prefab or override its fields", id)
		}
		se := world.SceneEntity{ID: id}
		for i := range types.Len() {
			ct := types.At(i)
			if !world.Stored(ct, core.ScenePersist) {
				continue
			}
			p := st.Get(e, ct.ID())
			if p == nil {
				continue
			}
			c := world.SceneComponent{Name: ct.Name(), Fields: []world.SceneField{}}
			for _, f := range ct.Schema().Fields {
				if f.Class.Persisted() && core.ScenePersist.Has(f.Class) {
					v, _ := ct.GetField(p, f.ID)
					c.Fields = append(c.Fields, world.SceneField{ID: f.ID, Value: v})
				}
			}
			se.Components = append(se.Components, c)
		}
		sc.Entities = append(sc.Entities, se)
	}
	d.sparse(sc, types)
	sc.Sort()
	return sc, nil
}

// held is capture as journal bytes, nil for no entities.
func (d *Document) held(ids []uuid.UUID) ([]byte, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	sc, err := d.capture(ids)
	if err != nil {
		return nil, err
	}
	st, _ := world.StoreOf(d.w)
	return world.MarshalScene(sc, st.Types())
}

// Source entities stay sorted on parse and after structural edits.
func (d *Document) sourceComponent(id uuid.UUID, name string) *world.SceneComponent {
	if d.original == nil {
		return nil
	}
	index, ok := slices.BinarySearchFunc(d.original.Entities, id, func(e world.SceneEntity, id uuid.UUID) int { return e.ID.Compare(id) })
	if !ok {
		return nil
	}
	components := d.original.Entities[index].Components
	for j := range components {
		if components[j].Name == name && components[j].Known() {
			return &components[j]
		}
	}
	return nil
}

func hasSourceField(c *world.SceneComponent, id core.FieldID) bool {
	return slices.ContainsFunc(c.Fields, func(f world.SceneField) bool { return f.ID == id })
}

// After a save and reopen the source contains the edited value. Restore
// the original omission policy only after the command batch succeeded.
// sparse always writes non-default values, including on redo.
func (d *Document) restoreOmissions(writes []write) {
	for _, w := range writes {
		if !w.Omitted {
			continue
		}
		schema, ok := d.w.App().Schemas().Component(w.Ref.Component)
		if !ok {
			continue
		}
		if c := d.sourceComponent(w.Ref.Entity, schema.Name); c != nil {
			c.Fields = slices.DeleteFunc(c.Fields, func(f world.SceneField) bool { return f.ID == w.Ref.Field })
		}
	}
}

// sparse makes a capture of the document's entities read like their scene:
// it adds back components the runtime store never held, leaves out
// defaults the scene leaves out, and qualifies references to other scenes.
func (d *Document) sparse(sc *world.Scene, types *world.Types) {
	byID := make(map[uuid.UUID]*world.SceneEntity, len(sc.Entities))
	for i := range sc.Entities {
		byID[sc.Entities[i].ID] = &sc.Entities[i]
	}
	defaults := make(map[string]any)
	for _, e := range d.original.Entities {
		dst := byID[e.ID]
		if dst == nil {
			continue
		}
		for _, c := range e.Components {
			i := slices.IndexFunc(dst.Components, func(have world.SceneComponent) bool { return have.Name == c.Name })
			if !c.Known() {
				if i < 0 {
					dst.Components = append(dst.Components, c)
				}
				continue
			}
			if i < 0 {
				continue
			}
			// Omitted fields should stay omitted after an unrelated edit
			// or undo. Explicit defaults in the source remain explicit.
			ct, _ := types.ByName(c.Name)
			if defaults[c.Name] == nil {
				defaults[c.Name] = ct.New()
			}
			current := &dst.Components[i]
			current.Fields = slices.DeleteFunc(current.Fields, func(f world.SceneField) bool {
				v, ok := ct.GetField(defaults[c.Name], f.ID)
				return ok && f.Value == v && !hasSourceField(&c, f.ID)
			})
		}
	}
	// Qualify references to other scenes' entities from the links the
	// document read, plus those its moves recorded (see MoveTo).
	world.QualifyLinks(sc, types, func(id uuid.UUID) (uuid.UUID, bool) {
		s, ok := d.links[id]
		return s, ok
	})
}

// swap takes the entities gone out of the world, puts come in and applies
// batch, all or nothing. The batch's changes are left in d.changes.
func (d *Document) swap(gone, come *world.Scene, batch *core.Batch) error {
	if d.preview {
		return ErrPreview
	}
	st, _ := world.StoreOf(d.w)
	leaving := make(map[uuid.UUID]bool, len(gone.Entities))
	for _, e := range gone.Entities {
		if _, ok := st.Lookup(e.ID); !ok || d.IsInstance(e.ID) {
			return core.Codef(core.CodeConflict, "replace conflict at %s", e.ID)
		}
		leaving[e.ID] = true
	}
	for _, e := range come.Entities {
		if _, ok := st.Lookup(e.ID); ok && !leaving[e.ID] || d.IsInstance(e.ID) {
			return core.Codef(core.CodeConflict, "replace conflict at %s", e.ID)
		}
	}
	for _, c := range batch.Commands {
		if d.IsInstance(c.Field.Entity) {
			if v, ok := d.baseField(c.Field); !ok || prefabReference(v) {
				return fmt.Errorf("unsupported prefab edit %s", c.Field)
			}
		}
	}
	prefabs, err := d.planInstances(gone.Instances, come.Instances, leaving)
	if err != nil {
		return err
	}
	source := come
	back := func() {}
	if prefabs != nil {
		// Members of prefab instances leave and come with the rest.
		members := world.Capture(st, core.ScenePersist)
		members.Entities = slices.DeleteFunc(members.Entities, func(e world.SceneEntity) bool { return !slices.Contains(prefabs.out, e.ID) })
		gone = &world.Scene{Entities: slices.Concat(gone.Entities, members.Entities)}
		come = &world.Scene{Entities: slices.Concat(come.Entities, prefabs.in)}
	}
	target := st.(core.CommandTarget)
	revisions := make([]uint64, len(gone.Entities))
	for i, e := range gone.Entities {
		revisions[i], _ = target.EntityRevision(e.ID)
	}
	rollback := func(err error) error {
		back()
		d.destroy(come)
		if _, undo := world.Instantiate(st, gone, core.ScenePersist); undo != nil {
			return errors.Join(err, undo)
		}
		for i, e := range gone.Entities {
			err = errors.Join(err, target.SetEntityRevision(e.ID, revisions[i]))
		}
		return err
	}
	d.destroy(gone)
	if _, err := world.Instantiate(st, come, core.ScenePersist); err != nil {
		return rollback(err)
	}
	if prefabs != nil {
		back = d.useInstances(prefabs)
		if err := d.stampInstances(prefabs.in, batch); err != nil {
			return rollback(err)
		}
	}
	d.changes = nil
	if err := d.applyStamped(source, batch); err != nil {
		return rollback(err)
	}
	for id, scene := range source.Links {
		if d.links == nil {
			d.links = map[uuid.UUID]uuid.UUID{}
		}
		d.links[id] = scene
	}
	d.original.Entities = slices.DeleteFunc(d.original.Entities, func(e world.SceneEntity) bool { return leaving[e.ID] })
	d.original.Entities = append(d.original.Entities, source.Entities...)
	d.original.Sort()
	for _, e := range gone.Entities {
		d.rowChanged(e.ID)
	}
	for _, e := range come.Entities {
		d.rowChanged(e.ID)
	}
	d.structural++
	return nil
}

// applyStamped applies batch after one write per entity of come that
// changes nothing. The bus gives those entities the batch's revision, as
// for any other edit: an entity put back at the revision it had would
// hide the step from preconditions and forks taken before it.
func (d *Document) applyStamped(come *world.Scene, batch *core.Batch) error {
	st, _ := world.StoreOf(d.w)
	target := st.(core.CommandTarget)
	var stamps []core.Command
	for _, e := range come.Entities {
		ref, ok := stampField(e, st.Types())
		if !ok {
			continue
		}
		v, err := target.ReadField(ref)
		if err != nil {
			return err
		}
		stamps = append(stamps, core.Command{Field: ref, Value: v})
	}
	// A batch that fails halfway through several is undone by the caller,
	// which takes the stamped entities out again.
	for len(stamps) > 0 && len(stamps)+len(batch.Commands) > core.MaxBatchCommands {
		n := min(len(stamps), core.MaxBatchCommands)
		if err := d.applyCommands(&core.Batch{Author: batch.Author, Label: batch.Label, Commands: stamps[:n]}); err != nil {
			return err
		}
		stamps = stamps[n:]
	}
	all := *batch
	all.Commands = append(stamps, batch.Commands...)
	if len(all.Commands) == 0 {
		return nil
	}
	return d.applyCommands(&all)
}

// stampField picks a field of e whose write advances the revision.
func stampField(e world.SceneEntity, types *world.Types) (core.FieldRef, bool) {
	for _, c := range e.Components {
		ct, ok := types.ByName(c.Name)
		if !ok || !c.Known() {
			continue
		}
		for _, f := range ct.Schema().Fields {
			if f.Class.Revisioned() && f.Class.Persisted() && f.Kind != core.KindArray {
				return core.FieldRef{Entity: e.ID, Component: ct.ID(), Field: f.ID}, true
			}
		}
	}
	return core.FieldRef{}, false
}

// restructure applies one step that takes the entities out out, brings the
// entities put in, rebuilding those the document already holds, and
// applies batch. It ignores entities of out already gone. It fills in r's
// entities and changes and journals it.
func (d *Document) restructure(put []world.SceneEntity, out []uuid.UUID, batch *core.Batch, r record) error {
	st, _ := world.StoreOf(d.w)
	var before []uuid.UUID
	for _, id := range out {
		if _, ok := st.Lookup(id); ok {
			before = append(before, id)
		}
	}
	if len(put)+len(before)+len(batch.Commands) == 0 {
		return core.Codef(core.CodeNotFound, "no entity to take out")
	}
	ids := make([]uuid.UUID, 0, len(put))
	come := &world.Scene{}
	for _, e := range put {
		if _, ok := st.Lookup(e.ID); ok {
			before = append(before, e.ID)
		} else if r.Request != nil {
			r.Request.Minted = append(r.Request.Minted, e.ID)
		}
		ids = append(ids, e.ID)
		come.Entities = append(come.Entities, cloneEntity(e))
	}
	var err error
	if r.Replaced, err = d.held(before); err != nil {
		return err
	}
	gone := &world.Scene{}
	if len(before) > 0 {
		if gone, err = world.ParseScene(r.Replaced, st.Types(), world.SceneMigrations()); err != nil {
			return err
		}
	}
	d.sparse(come, st.Types())
	come.Sort()
	if err := d.swap(gone, come, batch); err != nil {
		return err
	}
	// Writes to these entities are part of what they are now.
	own := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		own[id] = true
	}
	d.changes = slices.DeleteFunc(d.changes, func(c core.FieldChange) bool { return own[c.Field.Entity] })
	if r.Entities, err = d.held(ids); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendFields(r)
}

// cloneEntity copies what MarshalScene sorts, so the caller's entity
// stays as it was.
func cloneEntity(e world.SceneEntity) world.SceneEntity {
	e.Components = slices.Clone(e.Components)
	for i := range e.Components {
		e.Components[i].Fields = slices.Clone(e.Components[i].Fields)
	}
	return e
}
