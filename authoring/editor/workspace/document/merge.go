package document

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Resolution binds field choices to the exact inputs shown to the user.
type Resolution struct {
	inputs  [3][32]byte
	git     [32]byte
	Choices map[string]merge.Side
}

type Conflict struct {
	Document   *Document
	Resolution Resolution
	Fields     []merge.Conflict
}

func (c *Conflict) Error() string {
	return fmt.Sprintf("%s: %d merge conflict(s): %s", c.Document.w.Name(), len(c.Fields), c.Fields[0].Reason)
}
func (*Conflict) Unwrap() error { return ErrExternal }

// Choose takes one side for every conflicting field: merge.Ours keeps the
// editor's value, merge.Theirs the one on disk. Set a single entry of
// Resolution.Choices to choose per field.
func (c *Conflict) Choose(side merge.Side) {
	for _, f := range c.Fields {
		c.Resolution.Choices[f.Path] = side
	}
}

// RecoveryConflict compares a replayed document with its scene, changed on
// disk after the journal was written (see PendingMerge). It returns the
// fields both sides changed differently, each with both candidate values.
// Save refuses them until every one has an explicit choice. Independent
// changes merge on Save and return nil here.
func (d *Document) RecoveryConflict() (*Conflict, error) {
	if !d.pendingMerge {
		return nil, nil
	}
	disk, err := os.ReadFile(d.path)
	if err != nil {
		return nil, err
	}
	ours, err := d.Snapshot()
	if err != nil {
		return nil, err
	}
	_, _, err = d.reconcile(ours, disk, Resolution{})
	if c, ok := errors.AsType[*Conflict](err); ok {
		return c, nil
	}
	return nil, err
}

// SaveResolved rechecks all inputs before applying any choices. An edit
// made while the dialog was open triggers a fresh comparison.
func SaveResolved(docs []*Document, decisions map[*Document]Resolution) error {
	return saveDocuments(docs, false, decisions)
}

type replacement struct {
	source, flat *world.Scene
	files        *prefabFiles
	prefabs      world.PrefabSource
	leaves       map[uuid.UUID]leaf
	touched      map[core.FieldRef]bool
}

func (d *Document) reconcile(ours, disk []byte, r Resolution) ([]byte, *replacement, error) {
	// A transfer needs a joint conflict decision across both worlds.
	if len(d.pendingMoves) > 0 {
		return nil, nil, fmt.Errorf("%w: paired move", ErrExternal)
	}
	inputs := [3][32]byte{d.base, sha256.Sum256(ours), sha256.Sum256(disk)}
	if inputs != r.inputs {
		r = Resolution{inputs: inputs, Choices: map[string]merge.Side{}}
	}
	st, _ := world.StoreOf(d.w)
	result, err := merge.Scene(st.Types(), d.baseData, ours, disk, r.Choices)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrExternal, err)
	}
	if len(result.Conflicts) > 0 {
		if result.Data == nil {
			return nil, nil, fmt.Errorf("%w: %s", ErrExternal, result.Conflicts[0].Reason)
		}
		return nil, nil, &Conflict{d, r, result.Conflicts}
	}
	return d.prepareExternal(result.Data)
}

func (d *Document) prepareExternal(input []byte) ([]byte, *replacement, error) {
	if err := d.w.Commands().CheckReplacement(); err != nil {
		return nil, nil, err
	}
	st, _ := world.StoreOf(d.w)
	sc, err := world.ParseScene(input, st.Types(), world.SceneMigrations())
	if err != nil {
		return nil, nil, err
	}
	r := &replacement{source: sc}
	switch {
	case d.root == "":
		r.prefabs = d.prefabs
	case len(sc.Instances) > 0:
		// The prefabs can have changed together with the scene.
		if r.files, err = d.readPrefabs(); err != nil {
			return nil, nil, err
		}
		r.prefabs = r.files.source
	}
	tmp := Document{original: sc}
	r.flat, err = tmp.expand(r.prefabs, st.Types())
	if r.files != nil && r.files.err != nil {
		return nil, nil, r.files.err
	}
	if err != nil {
		return nil, nil, err
	}
	scratch := store.NewStore(st.Types())
	if _, err := world.Instantiate(scratch, r.flat, core.ScenePersist); err != nil {
		return nil, nil, err
	}
	if hasTransform(st) && !hasTransform(scratch) {
		return nil, nil, fmt.Errorf("%w: merge removes the last inspectable transform", ErrExternal)
	}
	r.leaves, r.touched = tmp.leaves, tmp.touched
	data, err := canonicalScene(input)
	return data, r, err
}

// The exact same expanded scene was instantiated in an empty scratch
// store during preflight. Keep the world and its command observers alive.
func (d *Document) install(r *replacement, revision uint64) {
	st, _ := world.StoreOf(d.w)
	ids := make([]uuid.UUID, st.Len())
	for i := range ids {
		ids[i] = st.ID(st.At(i))
	}
	for _, id := range ids {
		e, _ := st.Lookup(id)
		if err := st.Destroy(e); err != nil {
			panic(err)
		}
		d.rowChanged(id)
	}
	if _, err := world.Instantiate(st, r.flat, core.ScenePersist); err != nil {
		panic(err)
	}
	for _, e := range r.flat.Entities {
		ent, _ := st.Lookup(e.ID)
		if err := st.SetRevision(ent, revision); err != nil {
			panic(err)
		}
		d.rowChanged(e.ID)
	}
	d.original, d.leaves, d.touched = r.source, r.leaves, r.touched
	d.files, d.prefabs = r.files, r.prefabs
	for id, scene := range r.source.Links {
		if d.links == nil {
			d.links = map[uuid.UUID]uuid.UUID{}
		}
		d.links[id] = scene
	}
	d.history = history{}
	d.lastEdit, d.branch, d.redoEnd, d.current = 0, 0, 0, 0
	d.journal.barrier = d.journal.count
	d.changes = nil
}

func hasTransform(st world.Store) bool {
	for i := range st.Len() {
		if st.Has(st.At(i), world.TransformComponentID) {
			return true
		}
	}
	return false
}
