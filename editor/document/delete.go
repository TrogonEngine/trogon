package document

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// DeleteLeaf removes one unlocked authored entity in a single undo step. It
// refuses an entity with descendants. See [Document.Delete].
func (d *Document) DeleteLeaf(id uuid.UUID) error {
	plan, err := d.planDelete([]uuid.UUID{id})
	if err != nil {
		return err
	}
	if len(plan) != 1 {
		return fmt.Errorf("select a leaf in this scene")
	}
	return d.delete(plan, "Delete entity")
}

// Delete removes unlocked authored entities and everything under them in a
// single undo step, and returns how many that were. It never clears another
// entity's fields: while something else refers to one of them, in any scene
// of the project, it changes nothing and fails.
func (d *Document) Delete(ids []uuid.UUID) (int, error) {
	plan, err := d.planTaking(ids)
	if err != nil {
		return 0, err
	}
	own, instances, err := d.wholeInstances(plan)
	if err != nil {
		return 0, err
	}
	label := "Delete entity"
	if len(plan) > 1 {
		label = fmt.Sprintf("Delete %d entities", len(plan))
	}
	if len(instances) > 0 {
		return len(plan), d.exchange(label, own, instances, nil, nil)
	}
	return len(plan), d.delete(plan, label)
}

func (d *Document) delete(ids []uuid.UUID, label string) error {
	return d.restructure(nil, ids, &core.Batch{Label: label, Author: core.Author{Kind: core.AuthorEditor}}, record{Label: label})
}

// references indexes the project, with the scenes that are not loaded and
// with unsaved edits. owner is the index's key of this scene, or zero.
func (d *Document) references() (index *world.RefIndex, owner uuid.UUID, err error) {
	if d.root == "" {
		return nil, owner, fmt.Errorf("select an authored project entity")
	}
	f, err := d.readPrefabs()
	if err != nil {
		return nil, owner, err
	}
	open := map[string]*Document{}
	for _, peer := range d.projectDocuments() {
		if err := peer.checkSources(f); err != nil {
			return nil, owner, err
		}
		path, err := filepath.Abs(peer.path)
		if err != nil {
			return nil, owner, err
		}
		open[path] = peer
	}
	index = world.NewRefIndex()
	root, err := os.OpenRoot(d.root)
	if err != nil {
		return nil, owner, err
	}
	defer root.Close()
	for i, name := range f.scenes {
		data, err := root.ReadFile(name)
		if err != nil {
			return nil, owner, err
		}
		// The index is local to this check. Distinct keys also cover files
		// without sidecars. References use the entities' stable UUIDs.
		var key uuid.UUID
		binary.BigEndian.PutUint64(key[8:], uint64(i+1))
		if peer := open[filepath.Join(d.root, name)]; peer != nil {
			if sha256.Sum256(data) != peer.base {
				return nil, owner, fmt.Errorf("%s: %w", name, ErrExternal)
			}
			store, _ := world.StoreOf(peer.w)
			index.SetScene(key, world.Capture(store, core.ScenePersist), f.types)
			if peer == d {
				owner = key
			}
		} else if err := index.IndexFile(key, data, f.types, world.SceneMigrations(), f.source); err != nil {
			return nil, owner, fmt.Errorf("%s: %w", name, err)
		}
	}
	return index, owner, nil
}

// planDelete lists ids and their descendants. Include unloaded scenes and
// unsaved edits in the reference checks.
func (d *Document) planDelete(ids []uuid.UUID) ([]uuid.UUID, error) {
	out, err := d.planTaking(ids)
	if err == nil && slices.ContainsFunc(out, d.IsInstance) {
		return nil, fmt.Errorf("select authored entities of this scene")
	}
	return out, err
}

// planTaking is planDelete with members of prefab instances allowed.
func (d *Document) planTaking(ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("select an authored project entity")
	}
	index, owner, err := d.references()
	if err != nil {
		return nil, err
	}
	plan, err := index.PlanDelete(ids, world.RefsFail)
	if err != nil {
		return nil, err
	}
	st, _ := world.StoreOf(d.w)
	var out []uuid.UUID
	for _, target := range plan.Entities {
		obj, ok := st.Lookup(target.ID)
		if !ok || owner == (uuid.UUID{}) || target.Scene != owner {
			return nil, fmt.Errorf("select authored entities of this scene")
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return nil, fmt.Errorf("entity is locked")
		}
		out = append(out, target.ID)
	}
	if len(out) == 0 || len(plan.Assets) > 0 {
		return nil, fmt.Errorf("select an authored project entity")
	}
	return out, nil
}
