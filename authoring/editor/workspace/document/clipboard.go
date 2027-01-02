package document

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Clipboard is an immutable snapshot. Expanded prefab members become
// ordinary entities, so pasting never changes the source prefab.
type Clipboard struct{ data []byte }

func (c Clipboard) Empty() bool { return len(c.data) == 0 }

func (d *Document) Copy(ids []uuid.UUID) (Clipboard, error) {
	wanted := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	st, _ := world.StoreOf(d.w)
	sc := world.Capture(st, core.ScenePersist)
	sc.Entities = slices.DeleteFunc(sc.Entities, func(e world.SceneEntity) bool { return !wanted[e.ID] })
	if len(sc.Entities) == 0 || len(sc.Entities) != len(wanted) {
		return Clipboard{}, fmt.Errorf("missing selection")
	}
	// Preserve any opaque plugin payload as on save.
	for _, src := range d.original.Entities {
		if !wanted[src.ID] {
			continue
		}
		for _, c := range src.Components {
			if c.Known() {
				continue
			}
			i, ok := slices.BinarySearchFunc(sc.Entities, src.ID, func(e world.SceneEntity, id uuid.UUID) int { return e.ID.Compare(id) })
			if ok {
				sc.Entities[i].Components = append(sc.Entities[i].Components, c)
			}
		}
	}
	sc.Sort()
	b, err := world.MarshalScene(sc, st.Types())
	return Clipboard{b}, err
}

// Paste remaps only references within the selection. Redo reuses these
// IDs so later field writes in the journal still address the right entity.
func (d *Document) Paste(c Clipboard) (map[uuid.UUID]uuid.UUID, error) {
	st, _ := world.StoreOf(d.w)
	sc, err := world.ParseScene(c.data, st.Types(), world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	ids, err := sc.RemintChecked(uuid.NewV7, nil)
	if err != nil {
		return nil, err
	}
	data, err := world.MarshalScene(sc, st.Types())
	if err != nil {
		return nil, err
	}
	applied, err := d.insert("Paste", data)
	if !applied {
		return nil, err
	}
	return ids, err
}

func (d *Document) insert(label string, data []byte) (bool, error) {
	return d.insertRecord(record{Label: label, Entities: data})
}

func (d *Document) insertRecord(r record) (bool, error) {
	if err := d.applyEntities(r); err != nil {
		return false, err
	}
	d.current = uint64(d.journal.end) + 1
	return true, d.appendRecord(r)
}

func (d *Document) applyEntities(r record) error {
	if d.preview {
		return ErrPreview
	}
	if len(r.Replaced) > 0 || len(r.Changes) > 0 {
		return d.applyReplace(r)
	}
	st, _ := world.StoreOf(d.w)
	sc, err := world.ParseScene(r.Entities, st.Types(), world.SceneMigrations())
	if err != nil {
		return err
	}
	if len(sc.Instances) > 0 {
		return d.applyReplace(r)
	}
	if len(sc.Entities) == 0 {
		return fmt.Errorf("invalid paste record")
	}
	ids := make(map[uuid.UUID]bool, len(sc.Entities))
	for _, e := range sc.Entities {
		if _, exists := st.Lookup(e.ID); exists != r.Remove || d.IsInstance(e.ID) {
			return fmt.Errorf("paste conflict at %s", e.ID)
		}
		ids[e.ID] = true
	}
	remove := func() { d.destroy(sc) }
	// Links are hints for Snapshot, which uses only those its references
	// still need, so they are added and never taken back on undo.
	links := r.Links
	if !r.Remove {
		links = sc.Links
	}
	for id, scene := range links {
		if d.links == nil {
			d.links = map[uuid.UUID]uuid.UUID{}
		}
		d.links[id] = scene
	}
	if r.Remove {
		remove()
		d.original.Entities = slices.DeleteFunc(d.original.Entities, func(e world.SceneEntity) bool { return ids[e.ID] })
	} else {
		if _, err := world.Instantiate(st, sc, core.ScenePersist); err != nil {
			remove()
			return err
		}
		d.original.Entities = append(d.original.Entities, sc.Entities...)
		d.original.Sort()
	}
	for id := range ids {
		d.rowChanged(id)
	}
	d.structural++
	return nil
}
