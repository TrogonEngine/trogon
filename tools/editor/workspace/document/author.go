package document

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Undo with several authors (blueprint §10). History stays one journal;
// agent batches carry their receipt (agent, session, batch revision). The
// editor's Ctrl+Z walks the editor's own edits only, and an agent batch is
// undone, or a session rolled back, by a new step that reverts exactly the
// fields and entities those edits wrote. Such a step applies only where
// each still holds what the reverted edit left; otherwise it is refused as
// a conflict naming the entities, and nothing changes.

// editorAuthor is the By value of a revert the editor asked for.
const editorAuthor = "editor"

// UndoConflictError lists the entities whose fields changed after the
// edits a revert would take back, or that the revert would put on a parent
// cycle. Its code is [core.CodeConflict].
type UndoConflictError struct{ Entities []uuid.UUID }

func (e *UndoConflictError) Error() string {
	return fmt.Sprintf("%d entities changed since, first %s", len(e.Entities), e.Entities[0])
}

// applied is one forward record of the current history.
type applied struct {
	record
	pos int64 // one-based journal position, the record's identity
}

// agent reports an agent's batch that the human did not approve in the
// editor (Batch.Approved).
func (a applied) agent() bool {
	return a.Request != nil && a.Request.Agent != "" && !a.Request.Approved
}

// walk visits the records of the current history newest first, skipping
// those a later record reverted (and still reverts), until visit returns
// false.
func (d *Document) walk(visit func(applied) bool) error {
	reverted := make(map[int64]bool)
	for i := d.history.cursor - 1; i >= 0; i-- {
		s, err := d.at(i)
		if err != nil {
			return err
		}
		r, err := d.journal.read(s)
		if err != nil {
			return err
		}
		a := applied{r, s.offset + 1}
		if reverted[a.pos] {
			continue
		}
		for _, p := range r.Reverts {
			reverted[p] = true
		}
		if !visit(a) {
			return nil
		}
	}
	return nil
}

func (d *Document) top() (applied, bool, error) {
	if d.history.cursor == 0 {
		return applied{}, false, nil
	}
	s, err := d.at(d.history.cursor - 1)
	if err != nil {
		return applied{}, false, err
	}
	r, err := d.journal.read(s)
	return applied{r, s.offset + 1}, err == nil, err
}

// UndoOwn is the editor's Ctrl+Z. It steps back the editor's own edits
// only: when the newest edit is the editor's, it is [Document.Undo];
// when an agent batch is newer, it takes back the editor's latest edit
// still in effect as a new step and leaves the agent's work alone. Redo then
// still finds the edits that were undone before.
// [Document.Undo] stays plain navigation of the whole history.
// [UndoOwnChecked] does the same over every open document.
func (d *Document) UndoOwn() error {
	top, ok, err := d.top()
	if err != nil {
		return err
	}
	if !ok || top.own() {
		return d.navigate(-1) // the editor's own edit is newest: plain undo
	}
	return revertNewest([]*Document{d}, false)
}

// RedoOwn is the editor's Ctrl+Y, the counterpart of [Document.UndoOwn].
func (d *Document) RedoOwn() error {
	if d.history.cursor < d.history.count {
		return d.navigate(1)
	}
	return revertNewest([]*Document{d}, true)
}

// own reports whether a record is an original edit of the editor's.
func (a applied) own() bool { return !a.agent() && len(a.Reverts) == 0 }

// ownTarget finds what the editor's out-of-order undo (or redo) takes
// back: its latest edit still in effect, or for redo its latest undo of
// that kind still in effect. nil if there is none.
func (d *Document) ownTarget(redo bool) (*applied, error) {
	var target *applied
	err := d.walk(func(a applied) bool {
		if !redo {
			if !a.own() {
				return true
			}
			target = &a
			return false
		}
		switch {
		case a.agent() || a.By != "" && a.By != editorAuthor || a.Redo:
			return true // other authors' work, and redos already done
		case len(a.Reverts) > 0:
			target = &a // the editor's latest undo still in effect
		}
		return false // an original edit of the editor's ends redo
	})
	return target, err
}

func (d *Document) revertOwn(redo bool) error {
	target, err := d.ownTarget(redo)
	if err != nil {
		return err
	}
	if target == nil {
		return ErrHistory
	}
	label := "Undo "
	if redo {
		label = "Redo "
	}
	return d.revert([]applied{*target}, editorAuthor, redo, label+target.Label)
}

// UndoOwnChecked is the editor's Ctrl+Z (Ctrl+Y with redo) over the open
// documents, in the commit order [NavigateChecked] keeps. It never undoes
// an agent's batch. While the newest step of all documents is the
// editor's own, it is [NavigateChecked], with check, pairs and branches.
// Once an agent batch is newer, it takes back the editor's latest edit
// still in effect, in whichever document it is, as a new step; redo
// takes back the latest such undo.
func UndoOwnChecked(docs []*Document, redo bool, check func(*Document, string, []byte) error) error {
	if redo {
		if err := NavigateChecked(docs, true, check); !errors.Is(err, ErrHistory) {
			return err
		}
	} else {
		var newest *applied
		for _, d := range docs {
			top, ok, err := d.top()
			if err != nil {
				return err
			}
			if ok && (newest == nil || top.Order > newest.Order) {
				newest = &top
			}
		}
		if newest == nil || newest.own() {
			return NavigateChecked(docs, false, check)
		}
	}
	return revertNewest(docs, redo)
}

// newestTarget is the document of docs with the latest own target, or nil.
func newestTarget(docs []*Document, redo bool) (*Document, error) {
	var chosen *Document
	var at *applied
	for _, d := range docs {
		t, err := d.ownTarget(redo)
		if err != nil {
			return nil, err
		}
		if t != nil && (at == nil || t.Order > at.Order) {
			chosen, at = d, t
		}
	}
	if chosen == nil {
		return nil, ErrHistory
	}
	return chosen, nil
}

// revertNewest takes back the latest own target of docs as a new step.
func revertNewest(docs []*Document, redo bool) error {
	d, err := newestTarget(docs, redo)
	if err != nil {
		return err
	}
	if !redo {
		if err := keepRedo(docs); err != nil {
			return err
		}
	}
	return d.revertOwn(redo)
}

// keepRedo is called before a step that undoes out of order. That step cuts
// off what plain undo left to redo, so those edits are brought back and
// undone again as steps of the same kind, which redo finds. The documents
// end as they were. Edits that can only be undone in order are cut off.
func keepRedo(docs []*Document) error {
	var branch int64
	for _, d := range docs {
		branch = max(branch, d.lastEdit)
	}
	undone := 0
	for _, d := range docs {
		if d.branch < branch {
			continue
		}
		for i := d.history.cursor; i < d.redoEnd; i++ {
			s, err := d.at(i)
			if err != nil {
				return err
			}
			r, err := d.journal.read(s)
			if err != nil {
				return err
			}
			if a := (applied{r, s.offset + 1}); !a.own() || d.inOrder(a) {
				return nil
			}
			undone++
		}
	}
	for range undone {
		if err := Navigate(docs, true); err != nil {
			return err
		}
	}
	for range undone {
		d, err := newestTarget(docs, false)
		if err != nil {
			return err
		}
		if err := d.revertOwn(false); err != nil {
			return err
		}
	}
	return nil
}

// inOrder reports an edit that [Document.revert] cannot take back.
func (d *Document) inOrder(t applied) bool {
	if t.Opaque != nil || len(t.Lights) > 0 || len(t.Parents) > 0 || t.Peer != "" || len(t.Changes) == 0 && !t.structural() {
		return true
	}
	st, _ := world.StoreOf(d.w)
	for _, data := range [][]byte{t.Replaced, t.Entities} {
		if len(data) == 0 {
			continue
		}
		// A scene that cannot be read is for revert to report.
		if sc, err := world.ParseScene(data, st.Types(), world.SceneMigrations()); err == nil && len(sc.Instances) > 0 {
			return true
		}
	}
	return false
}

// UndoBatch takes back one agent batch, named by the revision its
// [BatchResult] reported (history.undo). by attributes the new step: an
// agent ID, or "" for the editor.
func (d *Document) UndoBatch(revision uint64, by string) error {
	var target *applied
	err := d.walk(func(a applied) bool {
		if a.agent() && a.Request.Revision == revision {
			target = &a
			return false
		}
		return true
	})
	if err != nil {
		return err
	}
	if target == nil {
		return core.Codef(core.CodeNotFound, "no batch %d in effect", revision)
	}
	return d.revert([]applied{*target}, cmpOr(by, editorAuthor), false, "Undo "+target.Label)
}

// RevertSession takes back, as one step, every batch of agent's session
// (any session when session is 0) at or after revision since that is still
// in effect (history.revert_session). by attributes the step as in
// [Document.UndoBatch]. It reports how many batches it reverted.
func (d *Document) RevertSession(agent string, session uint32, since uint64, by string) (int, error) {
	var targets []applied
	err := d.walk(func(a applied) bool {
		if a.agent() && a.Request.Agent == agent && (session == 0 || a.Request.Session == session) && a.Request.Revision >= since {
			targets = append(targets, a)
		}
		return true
	})
	if err != nil || len(targets) == 0 {
		return 0, err
	}
	label := fmt.Sprintf("Revert %s session %d", agent, session)
	return len(targets), d.revert(targets, cmpOr(by, editorAuthor), false, label)
}

// revert applies one step that takes back targets, newest first. Only
// field edits and steps over whole entities can be taken back out of
// order. It refuses where anything the targets wrote changed since, where
// an entity that would go is still referred to, and where the parents it
// brings back would form a cycle with later moves.
func (d *Document) revert(targets []applied, by string, redo bool, label string) error {
	st, _ := world.StoreOf(d.w)
	cur := st.(core.CommandTarget)
	types := st.Types()
	stale := make(map[uuid.UUID]bool)

	// whole holds the entities some target added, took out or rebuilt: as
	// they are now, then as each reverted target found them. nil is none.
	type sides struct {
		before, after map[uuid.UUID]*world.SceneEntity
	}
	steps := make([]sides, len(targets))
	whole := make(map[uuid.UUID]*world.SceneEntity)
	for i, t := range targets {
		if d.inOrder(t) {
			return core.Codef(core.CodeConflict, "%q can only be undone in order", t.Label)
		}
		for j, data := range [][]byte{t.Replaced, t.Entities} {
			m := make(map[uuid.UUID]*world.SceneEntity)
			if len(data) > 0 {
				sc, err := world.ParseScene(data, types, world.SceneMigrations())
				if err != nil {
					return err
				}
				for k := range sc.Entities {
					e := &sc.Entities[k]
					m[e.ID], whole[e.ID] = e, nil
				}
			}
			if (j == 0) != t.Remove {
				steps[i].before = m
			} else {
				steps[i].after = m
			}
		}
	}
	var present []uuid.UUID
	for id := range whole {
		if _, ok := st.Lookup(id); ok {
			present = append(present, id)
		}
	}
	if len(present) > 0 {
		sc, err := d.capture(present)
		if err != nil {
			return err
		}
		for i := range sc.Entities {
			whole[sc.Entities[i].ID] = &sc.Entities[i]
		}
	}

	want := make(map[core.FieldRef]core.Value)
	local := make(map[core.FieldRef]bool)
	var order []core.FieldRef
	for i, t := range targets {
		for _, m := range []map[uuid.UUID]*world.SceneEntity{steps[i].after, steps[i].before} {
			for id := range m {
				if !sameEntity(whole[id], steps[i].after[id], types) {
					stale[id] = true
				}
			}
		}
		for id := range steps[i].after {
			whole[id] = nil
		}
		for id, e := range steps[i].before {
			whole[id] = e
		}
		after, _, err := d.commands(t.record, t.Remove)
		if err != nil {
			return err
		}
		before, own, err := d.commands(t.record, !t.Remove)
		if err != nil {
			return err
		}
		maps.Copy(local, own)
		// One of the two is reversed: before[i] undoes after[n-1-i].
		for i := len(after) - 1; i >= 0; i-- {
			ref, undo := after[i].Field, before[len(after)-1-i].Value
			if e, ok := whole[ref.Entity]; ok {
				if e == nil {
					stale[ref.Entity] = true
					continue
				}
				ct, ok := types.ByID(ref.Component)
				if !ok {
					return core.Codef(core.CodeInvalid, "unknown component %d", ref.Component)
				}
				now, ok := entityField(e, ct, ref.Field)
				if !ok || !sameValue(now, after[i].Value) {
					stale[ref.Entity] = true
					continue
				}
				c := cloneEntity(*e)
				setEntityField(&c, ct.Name(), ref.Field, undo)
				whole[ref.Entity] = &c
				continue
			}
			v, ok := want[ref]
			if !ok {
				if v, err = cur.ReadField(ref); err != nil {
					stale[ref.Entity] = true
					continue
				}
				order = append(order, ref)
			}
			if !sameValue(v, after[i].Value) {
				stale[ref.Entity] = true
			}
			want[ref] = undo
		}
	}
	var put []world.SceneEntity
	var out []uuid.UUID
	for _, id := range slices.SortedFunc(maps.Keys(whole), uuid.UUID.Compare) {
		if e := whole[id]; e != nil {
			put = append(put, *e)
		} else if _, ok := st.Lookup(id); ok {
			out = append(out, id)
		}
	}
	cmds := make([]core.Command, 0, len(order))
	for _, ref := range order {
		cmds = append(cmds, core.Command{Field: ref, Value: want[ref]})
	}
	for _, r := range d.dangling(put, out, cmds) {
		stale[r.from] = true
	}
	for _, id := range parentCycles(st, movedParents(put, cmds)) {
		stale[id] = true
	}
	if len(stale) > 0 {
		return &core.CodedError{Code: core.CodeConflict, Msg: "undo refused", Err: &UndoConflictError{slices.SortedFunc(maps.Keys(stale), uuid.UUID.Compare)}}
	}

	author := core.Author{Kind: core.AuthorEditor}
	if by != editorAuthor {
		author.Kind = core.AuthorAgent
	}
	batch := &core.Batch{Author: author, Label: label, Commands: cmds}
	r := record{Label: label, By: by, Redo: redo}
	for _, t := range targets {
		r.Reverts = append(r.Reverts, t.pos)
	}
	if len(put)+len(out) > 0 {
		return d.restoring(local, func() error { return d.restructure(put, out, batch, r) })
	}
	if len(whole) > 0 && len(cmds) == 0 {
		// The targets cancel out, as an entity added and then removed.
		d.changes = nil
	} else if err := d.restoring(local, func() error { return d.applyCommands(batch) }); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendFields(r)
}

// sameEntity compares two entities as the world would hold them: fields
// left out are defaults. nil is an entity that does not exist.
func sameEntity(a, b *world.SceneEntity, types *world.Types) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.Components) != len(b.Components) {
		return false
	}
	for i := range a.Components {
		c := &a.Components[i]
		j := slices.IndexFunc(b.Components, func(o world.SceneComponent) bool { return o.Name == c.Name })
		if j < 0 {
			return false
		}
		o := &b.Components[j]
		if !c.Known() || !o.Known() {
			if c.Known() != o.Known() || !bytes.Equal(c.Raw, o.Raw) {
				return false
			}
			continue
		}
		ct, ok := types.ByName(c.Name)
		if !ok {
			return false
		}
		for _, f := range ct.Schema().Fields {
			if !f.Class.Persisted() || !core.ScenePersist.Has(f.Class) {
				continue
			}
			x, _ := entityField(a, ct, f.ID)
			y, _ := entityField(b, ct, f.ID)
			if !sameValue(x, y) {
				return false
			}
		}
	}
	return true
}

// entityField reads a field of e, its default where e leaves it out. ok
// is false without the component.
func entityField(e *world.SceneEntity, ct *world.ComponentType, id core.FieldID) (core.Value, bool) {
	i := slices.IndexFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == ct.Name() && c.Known() })
	if i < 0 {
		return core.Value{}, false
	}
	if v, ok := sceneField(e.Components[i].Fields, id); ok {
		return v, true
	}
	return ct.GetField(ct.New(), id)
}

func setEntityField(e *world.SceneEntity, component string, id core.FieldID, v core.Value) {
	for i := range e.Components {
		c := &e.Components[i]
		if c.Name != component {
			continue
		}
		j, ok := slices.BinarySearchFunc(c.Fields, id, func(f world.SceneField, id core.FieldID) int { return cmp.Compare(f.ID, id) })
		if ok {
			c.Fields[j].Value = v
		} else {
			c.Fields = slices.Insert(c.Fields, j, world.SceneField{ID: id, Value: v})
		}
		return
	}
}

// reference is one entity naming another.
type reference struct{ from, to uuid.UUID }

// dangling lists the references that would name no entity once put came
// in, out went and cmds were written: those to an entity of out, and
// parents the document does not hold. Any other unknown target may live in
// another scene.
func (d *Document) dangling(put []world.SceneEntity, out []uuid.UUID, cmds []core.Command) []reference {
	st, _ := world.StoreOf(d.w)
	types, schemas := st.Types(), d.w.App().Schemas()
	gone := make(map[uuid.UUID]bool, len(out))
	for _, id := range out {
		gone[id] = true
	}
	rebuilt := make(map[uuid.UUID]bool, len(put))
	for _, e := range put {
		rebuilt[e.ID] = true
	}
	written := make(map[core.FieldRef]bool, len(cmds))
	var refs []reference
	check := func(from uuid.UUID, c core.ComponentID, v core.Value) {
		for to := range entityRefs(v) {
			_, held := st.Lookup(to)
			if gone[to] || c == world.ParentComponentID && !held && !rebuilt[to] {
				refs = append(refs, reference{from, to})
			}
		}
	}
	for _, c := range cmds {
		written[c.Field] = true
		if f, ok := schemas.Field(c.Field.Component, c.Field.Field); ok && f.Reference == "entity" {
			check(c.Field.Entity, c.Field.Component, c.Value)
		}
	}
	// Only the fields that can name an entity are read.
	type source struct {
		ct    *world.ComponentType
		field core.FieldID
	}
	var sources []source
	for i := range types.Len() {
		ct := types.At(i)
		for _, f := range ct.Schema().Fields {
			if f.Reference == "entity" && f.Class.Persisted() {
				sources = append(sources, source{ct, f.ID})
			}
		}
	}
	for i := range put {
		for _, s := range sources {
			if v, ok := entityField(&put[i], s.ct, s.field); ok {
				check(put[i].ID, s.ct.ID(), v)
			}
		}
	}
	if len(gone) == 0 {
		return refs
	}
	for i := range st.Len() {
		e := st.At(i)
		id := st.ID(e)
		if gone[id] || rebuilt[id] {
			continue
		}
		for _, s := range sources {
			if p := st.Get(e, s.ct.ID()); p != nil && !written[core.FieldRef{Entity: id, Component: s.ct.ID(), Field: s.field}] {
				v, _ := s.ct.GetField(p, s.field)
				for to := range entityRefs(v) {
					if gone[to] {
						refs = append(refs, reference{id, to})
					}
				}
			}
		}
	}
	return refs
}

// movedParents returns the parents that put and cmds give to entities.
func movedParents(put []world.SceneEntity, cmds []core.Command) map[uuid.UUID]uuid.UUID {
	parents := make(map[uuid.UUID]uuid.UUID)
	for i := range put {
		parents[put[i].ID], _ = parentOf(put[i].Components)
	}
	for _, c := range cmds {
		if c.Field.Component == world.ParentComponentID && c.Value.Kind() == core.KindUUID {
			parents[c.Field.Entity] = c.Value.UUID()
		}
	}
	return parents
}

// parentCycles returns the entities of st that would be their own ancestors
// once those of parents hang where it says. Two valid trees can form a cycle
// when combined. A cycle that st already has is not reported.
func parentCycles(st world.Store, parents map[uuid.UUID]uuid.UUID) []uuid.UUID {
	// Completed chains are remembered, so long shared paths are linear.
	done := make(map[uuid.UUID]bool)
	var path, out []uuid.UUID
	for start := range parents {
		path = path[:0]
		moved := false
		for id := start; id != (uuid.UUID{}); {
			if finished, seen := done[id]; seen {
				if !finished {
					cycle := path[slices.Index(path, id):]
					for _, id := range cycle {
						p, ok := parents[id]
						moved = moved || ok && p != parentID(st, id)
					}
					if moved {
						out = append(out, cycle...)
					}
				}
				break
			}
			done[id] = false
			path = append(path, id)
			p, ok := parents[id]
			if !ok {
				p = parentID(st, id)
			}
			id = p
		}
		for _, id := range path {
			done[id] = true
		}
	}
	return out
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
