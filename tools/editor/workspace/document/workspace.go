package document

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Workspace is an agent's sandbox world, forked from a document's edit
// world by full copy (blueprint §10, Stage A). It holds the workspace's
// authored layer: commands sent to [Workspace.World] change it, and
// nothing else does. Simulation runs on a play copy ([Workspace.Play]), so
// spawned entities, moved bodies and runtime fields never reach what
// [Document.Merge] lands.
//
// The copy goes through the binary world encoding with [world.Clone], the
// path Play-in-Editor and the playtest proposal preview already take, and
// the encoded bytes are kept as the fork base for the merge.
//
// A workspace is used on the app thread, like its document.
type Workspace struct {
	doc  *Document
	w    *core.World
	base []byte // the edit world at the fork, binary world encoding (ScenePersist)
	// revs holds each entity's revision in the edit world at the fork;
	// the merge sends them as preconditions.
	revs map[uuid.UUID]uint64
	// prefabs holds a digest of every prefab the document instantiates,
	// read through its prefab source at the fork.
	prefabs map[uuid.UUID][32]byte
	// sim is the play copy simulation runs on, made from the authored
	// layer at revision simRev (see Sim).
	sim    *core.World
	simRev uint64
}

// Fork copies the document's edit world into a new edit world called name,
// such as "ws:7". The document's world, history and journal are only
// read.
func (d *Document) Fork(name string) (*Workspace, error) {
	app := d.w.App()
	w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	src, _ := world.StoreOf(d.w)
	dst, _ := world.StoreOf(w)
	base, err := world.Clone(dst, src, core.ScenePersist, nil)
	if err != nil {
		return nil, errors.Join(err, app.DestroyWorld(w))
	}
	dst.Propagate()
	ws := &Workspace{doc: d, w: w, base: base, revs: make(map[uuid.UUID]uint64, src.Len())}
	target := src.(core.CommandTarget)
	for i := range src.Len() {
		id := src.ID(src.At(i))
		if ws.revs[id], err = target.EntityRevision(id); err != nil {
			return nil, errors.Join(err, app.DestroyWorld(w))
		}
	}
	if ws.prefabs, err = d.prefabDigests(); err != nil {
		return nil, errors.Join(err, app.DestroyWorld(w))
	}
	w.SetDerivedResource[*Workspace](ws)
	return ws, nil
}

// Of returns the document whose edit world w is, such as "edit:room.scene",
// for hosts like the agent API that find worlds by name.
func Of(w *core.World) (*Document, bool) { return w.Resource[*Document]() }

// WorkspaceOf returns the workspace whose authored layer w is.
func WorkspaceOf(w *core.World) (*Workspace, bool) { return w.Resource[*Workspace]() }

// prefabDigests hashes, through the document's prefab source, each prefab
// its scene instantiates. A prefab the source no longer has gets the zero
// digest.
func (d *Document) prefabDigests() (map[uuid.UUID][32]byte, error) {
	out := make(map[uuid.UUID][32]byte)
	if d.files != nil {
		// Include transitive sources and read disk again at merge. The edit
		// world's cached expansion can outlive an external prefab edit.
		files, err := d.readPrefabs()
		if err != nil {
			return nil, err
		}
		if err := d.checkSources(files); err != nil {
			return nil, err
		}
		for id := range d.files.parsed {
			out[id] = sha256.Sum256(files.assets[id].after)
		}
		return out, nil
	}
	if d.prefabs == nil {
		return out, nil
	}
	st, _ := world.StoreOf(d.w)
	for _, in := range d.original.Instances {
		if _, done := out[in.Prefab]; done {
			continue
		}
		p, ok := d.prefabs(in.Prefab)
		if !ok {
			out[in.Prefab] = [32]byte{}
			continue
		}
		data, err := world.MarshalScene(p, st.Types())
		if err != nil {
			return nil, err
		}
		out[in.Prefab] = sha256.Sum256(data)
	}
	return out, nil
}

// Document returns the document the workspace was forked from.
func (ws *Workspace) Document() *Document { return ws.doc }

// World returns the workspace's authored layer.
func (ws *Workspace) World() *core.World { return ws.w }

// Play copies the authored layer into a new play world called name for
// simulation (sim.reset, test.run). The copy is step-only: it ticks when
// asked (World.RequestTicks), never on the App's free-running clock. The
// caller owns the play world and
// destroys it; resetting the simulation is destroying it and calling Play
// again. Nothing the play world does reaches the authored layer.
func (ws *Workspace) Play(name string) (*core.World, error) {
	app := ws.w.App()
	w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		return nil, err
	}
	src, _ := world.StoreOf(ws.w)
	dst, _ := world.StoreOf(w)
	if _, err := world.Clone(dst, src, core.SnapshotPersist, nil); err != nil {
		return nil, errors.Join(err, app.DestroyWorld(w))
	}
	dst.Propagate()
	return w, nil
}

// Sim returns the play copy the workspace's simulation runs on (sim.*),
// called name. It is made with [Workspace.Play] on first use, and made
// again, dropping the run so far, once the authored layer is no longer at
// revision rev, the caller's count of the batches it applied: simulation
// always starts from the latest authored state. fresh reports a new copy.
func (ws *Workspace) Sim(name string, rev uint64) (w *core.World, fresh bool, err error) {
	if ws.w == nil {
		return nil, false, errors.New("workspace discarded")
	}
	if ws.sim != nil && ws.simRev == rev {
		return ws.sim, false, nil
	}
	if err := ws.DropSim(); err != nil {
		return nil, false, err
	}
	if ws.sim, err = ws.Play(name); err != nil {
		return nil, false, err
	}
	ws.simRev = rev
	return ws.sim, true, nil
}

// DropSim destroys the simulation's play copy, if there is one.
func (ws *Workspace) DropSim() error {
	if ws.sim == nil {
		return nil
	}
	w := ws.sim
	ws.sim = nil
	if !w.Alive() {
		return nil // already gone, as at shutdown, which destroys newest first
	}
	return w.App().DestroyWorld(w)
}

// Discard destroys the workspace's authored layer and its simulation copy.
// Other play worlds made from it belong to their callers.
func (ws *Workspace) Discard() error {
	if ws.w == nil {
		return nil
	}
	w := ws.w
	ws.w = nil
	return errors.Join(ws.DropSim(), w.App().DestroyWorld(w))
}

// MergeConflict is one reason a merge cannot land.
type MergeConflict struct {
	Entity uuid.UUID // the entity concerned; nil for a prefab
	Prefab uuid.UUID // the prefab whose document changed; nil otherwise
	// Reason is "changed" (the entity was written in the edit world since
	// the fork), "deleted" (it is gone from the edit world), "reference"
	// (a merged field refers to an entity gone from the edit world, or the
	// edit world still refers to one the workspace took out), "cycle" (the
	// moves of both sides would make the entity its own ancestor), "prefab" (a
	// prefab document changed since the fork, or Entity is a prefab's
	// member and the workspace took it out or changed its components) or
	// "added" (the workspace created the entity and its ID is taken in the
	// edit world). A diff lists what a merge would add, take out and
	// rebuild as "added", "removed" and "components".
	Reason string
}

// MergeConflictError carries the whole conflict list of a refused merge.
// Its code is [core.CodeConflict].
type MergeConflictError struct{ Conflicts []MergeConflict }

func (e *MergeConflictError) Error() string {
	c := e.Conflicts[0]
	what := c.Entity
	if c.Prefab != (uuid.UUID{}) {
		what = c.Prefab
	}
	return fmt.Sprintf("%d conflicts, first %s %s", len(e.Conflicts), c.Reason, what)
}

// Diff returns what the workspace changed since the fork: authored and
// editor fields, as commands, and the entities it added, removed or gave
// other components. Runtime fields are not compared: they are not part of
// the authored layer.
func (ws *Workspace) Diff() ([]core.Command, []MergeConflict, error) {
	cmds, structural, _, err := ws.diff()
	return cmds, structural, err
}

// diff is [Workspace.Diff] that also returns the added and rebuilt
// entities as the workspace holds them now.
func (ws *Workspace) diff() (cmds []core.Command, structural []MergeConflict, put []world.SceneEntity, err error) {
	if ws.w == nil {
		return nil, nil, nil, errors.New("workspace discarded")
	}
	app := ws.w.App()
	tmp, err := app.CreateWorld(core.WorldConfig{Name: ws.w.Name() + ":base", Mode: core.WorldEdit})
	if err != nil {
		return nil, nil, nil, err
	}
	defer func() { err = errors.Join(err, app.DestroyWorld(tmp)) }()
	bst, _ := world.StoreOf(tmp)
	if err := world.LoadWorld(bst, ws.base, core.ScenePersist); err != nil {
		return nil, nil, nil, err
	}
	cur, _ := world.StoreOf(ws.w)
	now := world.Capture(cur, core.ScenePersist)
	cmds, structural = diffScenes(world.Capture(bst, core.ScenePersist), now, cur.Types())
	whole := make(map[uuid.UUID]bool)
	for _, c := range structural {
		whole[c.Entity] = c.Reason != "removed"
	}
	for _, e := range now.Entities {
		if whole[e.ID] {
			put = append(put, e)
		}
	}
	return cmds, structural, put, err
}

// diffScenes compares two captures field by field. A field missing from a
// capture holds its component's default value. An entity with other
// components than before is structural, and its fields are not listed.
func diffScenes(base, cur *world.Scene, types *world.Types) ([]core.Command, []MergeConflict) {
	index := func(sc *world.Scene) map[uuid.UUID]*world.SceneEntity {
		m := make(map[uuid.UUID]*world.SceneEntity, len(sc.Entities))
		for i := range sc.Entities {
			m[sc.Entities[i].ID] = &sc.Entities[i]
		}
		return m
	}
	was, now := index(base), index(cur)
	var cmds []core.Command
	var structural []MergeConflict
	for _, e := range cur.Entities {
		b, ok := was[e.ID]
		if !ok {
			structural = append(structural, MergeConflict{Entity: e.ID, Reason: "added"})
			continue
		}
		if !sameComponents(b, &e) {
			structural = append(structural, MergeConflict{Entity: e.ID, Reason: "components"})
			continue
		}
		for _, c := range e.Components {
			ct, ok := types.ByName(c.Name)
			if !ok || !c.Known() {
				continue
			}
			var before []world.SceneField
			for _, bc := range b.Components {
				if bc.Name == c.Name {
					before = bc.Fields
				}
			}
			def := ct.New()
			for _, f := range ct.Schema().Fields {
				if !f.Class.Revisioned() {
					continue
				}
				nv, nok := sceneField(c.Fields, f.ID)
				bv, bok := sceneField(before, f.ID)
				if !nok && !bok {
					continue
				}
				if !nok {
					nv, _ = ct.GetField(def, f.ID)
				}
				if !bok {
					bv, _ = ct.GetField(def, f.ID)
				}
				if !sameValue(nv, bv) {
					cmds = append(cmds, core.SetField(e.ID, ct.ID(), f.ID, nv))
				}
			}
		}
	}
	for _, e := range base.Entities {
		if _, ok := now[e.ID]; !ok {
			structural = append(structural, MergeConflict{Entity: e.ID, Reason: "removed"})
		}
	}
	return cmds, structural
}

// sameComponents reports whether two captured entities have the same
// components. Captures list them in one order.
func sameComponents(a, b *world.SceneEntity) bool {
	return slices.EqualFunc(a.Components, b.Components, func(x, y world.SceneComponent) bool { return x.Name == y.Name })
}

func sceneField(fs []world.SceneField, id core.FieldID) (core.Value, bool) {
	i, ok := slices.BinarySearchFunc(fs, id, func(f world.SceneField, id core.FieldID) int { return cmp.Compare(f.ID, id) })
	if !ok {
		return core.Value{}, false
	}
	return fs[i].Value, true
}

// sameValue compares two values by their wire encoding.
func sameValue(a, b core.Value) bool {
	return bytes.Equal(core.AppendField(nil, 1, a), core.AppendField(nil, 1, b))
}

// Merge lands the workspace's authored changes in the document as one
// attributed undo step through [Document.ApplyBatch]: b supplies the
// agent, session, idempotency key and label, and Merge fills in the edits,
// with one precondition per entity it changes or takes out, at its fork
// revision. Entities the workspace added keep the IDs they have there. If
// anything the workspace touched changed in the edit world since the fork,
// nothing is applied and the error is a [MergeConflictError] listing every
// conflict. A workspace with no changes returns a zero result.
func (d *Document) Merge(ws *Workspace, b Batch) (BatchResult, error) {
	if ws.doc != d {
		return BatchResult{}, core.Codef(core.CodeInvalid, "workspace was forked from another document")
	}
	cmds, structural, put, err := ws.diff()
	if err != nil {
		return BatchResult{}, err
	}
	var conflicts []MergeConflict
	conflict := func(id uuid.UUID, reason string) {
		conflicts = append(conflicts, MergeConflict{Entity: id, Reason: reason})
	}
	st, _ := world.StoreOf(d.w)
	schemas := d.w.App().Schemas()
	target := st.(core.CommandTarget)
	var pre []core.Precondition
	checked := make(map[uuid.UUID]bool)
	// unchanged requires an entity the fork had to be as it was then. The
	// batch carries the same preconditions again when a merge is retried.
	unchanged := func(id uuid.UUID) error {
		if checked[id] {
			return nil
		}
		checked[id] = true
		pre = append(pre, core.Precondition{Entity: id, Revision: ws.revs[id]})
		if _, ok := st.Lookup(id); !ok {
			conflict(id, "deleted")
			return nil
		}
		rev, err := target.EntityRevision(id)
		if err != nil {
			return err
		}
		if rev != ws.revs[id] {
			conflict(id, "changed")
		}
		return nil
	}
	added := make(map[uuid.UUID]bool)
	var out []uuid.UUID
	held := false // some entity of out is still there
	for _, c := range structural {
		if c.Reason == "added" {
			added[c.Entity] = true
			if _, taken := st.Lookup(c.Entity); taken {
				conflict(c.Entity, "added")
			}
			continue
		}
		if d.IsInstance(c.Entity) {
			conflict(c.Entity, "prefab")
			continue
		}
		if c.Reason == "removed" {
			out = append(out, c.Entity)
			if _, ok := st.Lookup(c.Entity); !ok {
				continue // gone on both sides
			}
			held = true
			rev, err := target.EntityRevision(c.Entity)
			if err != nil {
				return BatchResult{}, err
			}
			if rev != ws.revs[c.Entity] {
				conflict(c.Entity, "changed")
			}
			continue
		}
		if err := unchanged(c.Entity); err != nil {
			return BatchResult{}, err
		}
	}
	refer := func(field core.FieldRef, v core.Value) {
		if f, ok := schemas.Field(field.Component, field.Field); !ok || f.Reference != "entity" {
			return
		}
		var external map[uuid.UUID]bool
		for ref := range entityRefs(v) {
			if _, ok := st.Lookup(ref); ok || added[ref] {
				continue
			}
			// Rebuilding a component list also brings its unchanged
			// cross-scene links. Only preserve a target already present
			// in this field that was outside the room at fork time.
			if _, local := ws.revs[ref]; !local && !added[field.Entity] {
				if external == nil {
					external = make(map[uuid.UUID]bool)
					if before, err := target.ReadField(field); err == nil {
						for id := range entityRefs(before) {
							external[id] = true
						}
					}
				}
				if external[ref] {
					continue
				}
			}
			conflict(ref, "reference")
		}
	}
	for _, e := range put {
		for _, c := range e.Components {
			if ct, ok := st.Types().ByName(c.Name); ok {
				for _, f := range c.Fields {
					refer(core.FieldRef{Entity: e.ID, Component: ct.ID(), Field: f.ID}, f.Value)
				}
			}
		}
	}
	for _, c := range cmds {
		refer(c.Field, c.Value)
		if err := unchanged(c.Field.Entity); err != nil {
			return BatchResult{}, err
		}
	}
	for _, r := range d.dangling(put, out, cmds) {
		conflict(r.to, "reference")
	}
	for _, id := range parentCycles(st, movedParents(put, cmds)) {
		conflict(id, "cycle")
	}
	now, err := d.prefabDigests()
	if err != nil {
		return BatchResult{}, err
	}
	for id, digest := range ws.prefabs {
		if now[id] != digest {
			conflicts = append(conflicts, MergeConflict{Prefab: id, Reason: "prefab"})
		}
	}
	// A retry of a merge that landed replays its receipt; ApplyBatch
	// checks that the request is the same.
	retry := false
	if entry, ok := d.journal.requests[requestKey{b.AgentID, b.IdempotencyKey}]; ok && entry.expires > time.Now().UnixMilli() {
		retry = true
	}
	if len(conflicts) > 0 && !retry {
		slices.SortFunc(conflicts, func(a, b MergeConflict) int {
			return cmp.Or(cmp.Compare(a.Reason, b.Reason), a.Entity.Compare(b.Entity), a.Prefab.Compare(b.Prefab))
		})
		return BatchResult{}, &core.CodedError{Code: core.CodeConflict, Msg: "workspace merge", Err: &MergeConflictError{slices.Compact(conflicts)}}
	}
	if len(cmds)+len(put) == 0 && !held && !retry {
		return BatchResult{}, nil
	}
	if b.Label == "" {
		b.Label = "Merge " + ws.w.Name()
	}
	b.Commands, b.Preconditions, b.Put, b.Remove, b.Spawns = cmds, pre, put, out, nil
	return d.ApplyBatch(b)
}

// entityRefs yields the non-nil entity IDs a UUID or UUID array value
// holds.
func entityRefs(v core.Value) func(func(uuid.UUID) bool) {
	return func(yield func(uuid.UUID) bool) {
		switch v.Kind() {
		case core.KindUUID:
			if id := v.UUID(); id != (uuid.UUID{}) {
				yield(id)
			}
		case core.KindArray:
			a := v.Array()
			for i := range a.Len() {
				if el := a.At(i); el.Kind() == core.KindUUID && el.UUID() != (uuid.UUID{}) {
					if !yield(el.UUID()) {
						return
					}
				}
			}
		}
	}
}
