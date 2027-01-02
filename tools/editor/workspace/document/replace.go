package document

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Replace takes out the entities remove and adds entities, each given
// with its ID and components, as one journal step: one undo restores the
// removed entities as they were and takes the added ones out again. An
// added entity may reuse the ID of a removed one. IDs in remove that the
// scene does not hold are ignored. Opaque components (with Raw set) are
// kept like those read from the scene file. At least one entity must be
// added.
func (d *Document) Replace(label string, remove []uuid.UUID, entities []world.SceneEntity) error {
	if len(entities) == 0 {
		return errors.New("nothing to add")
	}
	st, _ := world.StoreOf(d.w)
	var present []uuid.UUID
	for _, id := range remove {
		if _, ok := st.Lookup(id); ok && !slices.Contains(present, id) {
			present = append(present, id)
		}
	}
	r := record{Label: label}
	var err error
	if r.Replaced, err = d.held(present); err != nil {
		return err
	}
	sc := &world.Scene{}
	for _, e := range entities {
		// MarshalScene sorts both slices. Keep the caller's payload intact.
		cs := slices.Clone(e.Components)
		for j := range cs {
			cs[j].Fields = slices.Clone(cs[j].Fields)
		}
		sc.Entities = append(sc.Entities, world.SceneEntity{ID: e.ID, Components: cs})
	}
	data, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return err
	}
	r.Entities = data
	// Without removals this is a plain insert.
	_, err = d.insertRecord(r)
	return err
}

// applyReplace swaps the record's two entity sets and writes its changes:
// forward it removes Replaced and adds Entities, and with Remove set the
// other way round.
func (d *Document) applyReplace(r record) error {
	st, _ := world.StoreOf(d.w)
	parse := func(data []byte) (*world.Scene, error) {
		if len(data) == 0 {
			return &world.Scene{}, nil
		}
		sc, err := world.ParseScene(data, st.Types(), world.SceneMigrations())
		if err == nil && (len(sc.Entities)+len(sc.Instances) == 0) {
			err = fmt.Errorf("invalid replace record")
		}
		return sc, err
	}
	come, err := parse(r.Entities)
	if err != nil {
		return err
	}
	gone, err := parse(r.Replaced)
	if err != nil {
		return err
	}
	if r.Remove {
		gone, come = come, gone
	}
	cmds, local, err := d.commands(r, r.Remove)
	if err != nil {
		return err
	}
	return d.restoring(local, func() error {
		return d.swap(gone, come, &core.Batch{Label: r.Label, Author: core.Author{Kind: core.AuthorEditor}, Commands: cmds})
	})
}

// destroy removes sc's entities from the store, where present.
func (d *Document) destroy(sc *world.Scene) {
	st, _ := world.StoreOf(d.w)
	for _, e := range sc.Entities {
		if obj, ok := st.Lookup(e.ID); ok {
			_ = st.Destroy(obj)
		}
	}
	st.HierarchyChanged()
	st.Propagate()
}
