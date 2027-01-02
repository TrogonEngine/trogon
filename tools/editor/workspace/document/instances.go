package document

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Steps that put whole prefab instances in a scene or take them out. The
// journal keeps such a step like any other step over whole objects, as the
// scene parts before and after it (record.Replaced and record.Entities).
// Those parts hold the instances, not their expanded members, so that redo
// reads the prefab again.

// instanceSwap is what the document becomes when some instances leave and
// others come. It is worked out before anything changes.
type instanceSwap struct {
	instances []world.Instance
	leaves    map[uuid.UUID]leaf
	touched   map[core.FieldRef]bool
	files     *prefabFiles
	source    world.PrefabSource
	out       []uuid.UUID         // members that leave
	in        []world.SceneEntity // members that come
}

// InstanceMembers lists the objects of one prefab instance, in ID order.
func (d *Document) InstanceMembers(instance uuid.UUID) []uuid.UUID {
	var ids []uuid.UUID
	for id, l := range d.leaves {
		if d.original.Instances[l.instance].ID == instance {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids
}

// InstanceOf returns the prefab instance an object belongs to, and the
// prefab it is made from.
func (d *Document) InstanceOf(id uuid.UUID) (instance, prefab uuid.UUID, ok bool) {
	l, ok := d.leaves[id]
	if !ok {
		return instance, prefab, false
	}
	in := d.original.Instances[l.instance]
	return in.ID, in.Prefab, true
}

// PrefabContents returns the objects of a prefab as an instance without any
// change of its own would have them, with the IDs they have in the prefab.
func (d *Document) PrefabContents(prefab uuid.UUID) (*world.Scene, error) {
	files, src, err := d.freshPrefabs()
	if err != nil {
		return nil, err
	}
	return expandPrefab(prefab, files, src, d.w.App().MustResource[*world.Types]())
}

func expandPrefab(prefab uuid.UUID, files *prefabFiles, src world.PrefabSource, types *world.Types) (*world.Scene, error) {
	p, ok := src(prefab)
	if !ok {
		if files != nil && files.err != nil {
			return nil, files.err
		}
		return nil, fmt.Errorf("missing prefab %s", prefab)
	}
	flat, _, err := world.Expand(p, src, types)
	return flat, err
}

// freshPrefabs reads the prefabs of the project again, because one may be
// newer than this document. It refuses when a prefab the scene already uses
// changed on disk.
func (d *Document) freshPrefabs() (*prefabFiles, world.PrefabSource, error) {
	if d.root == "" {
		if d.prefabs == nil {
			return nil, nil, fmt.Errorf("scene requires a prefab source")
		}
		return nil, d.prefabs, nil
	}
	f, err := d.readPrefabs()
	if err != nil {
		return nil, nil, err
	}
	if err := d.checkSources(f); err != nil {
		return nil, nil, err
	}
	return f, f.source, nil
}

// collapsed returns instances as the scene would save them now.
func (d *Document) collapsed(ids []uuid.UUID) ([]world.Instance, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	st, _ := world.StoreOf(d.w)
	sc := &world.Scene{}
	if err := d.collapse(sc, st); err != nil {
		return nil, err
	}
	var out []world.Instance
	for _, id := range ids {
		i := slices.IndexFunc(sc.Instances, func(in world.Instance) bool { return in.ID == id })
		if i < 0 {
			return nil, core.Codef(core.CodeNotFound, "prefab instance %s does not exist", id)
		}
		out = append(out, sc.Instances[i])
	}
	return out, nil
}

// planInstances works out the document after gone leaves and come is put in.
// It returns nil when neither holds an instance.
func (d *Document) planInstances(gone, come []world.Instance, leaving map[uuid.UUID]bool) (*instanceSwap, error) {
	if len(gone)+len(come) == 0 {
		return nil, nil
	}
	st, _ := world.StoreOf(d.w)
	p := &instanceSwap{touched: maps.Clone(d.touched)}
	leave := make(map[uuid.UUID]bool, len(gone))
	for _, in := range gone {
		if !slices.ContainsFunc(d.original.Instances, func(have world.Instance) bool { return have.ID == in.ID }) {
			return nil, core.Codef(core.CodeConflict, "replace conflict at prefab instance %s", in.ID)
		}
		leave[in.ID] = true
		p.out = append(p.out, d.InstanceMembers(in.ID)...)
	}
	out := make(map[uuid.UUID]bool, len(p.out))
	for _, id := range p.out {
		out[id] = true
	}
	maps.DeleteFunc(p.touched, func(ref core.FieldRef, _ bool) bool { return out[ref.Entity] })
	for _, in := range d.original.Instances {
		if !leave[in.ID] {
			p.instances = append(p.instances, in)
		}
	}
	coming := make(map[uuid.UUID]bool, len(come))
	for _, in := range come {
		if coming[in.ID] || slices.ContainsFunc(p.instances, func(have world.Instance) bool { return have.ID == in.ID }) {
			return nil, core.Codef(core.CodeConflict, "replace conflict at prefab instance %s", in.ID)
		}
		coming[in.ID] = true
		p.instances = append(p.instances, in)
	}
	// The leaves point into this slice by index, so it needs its final
	// order now.
	slices.SortFunc(p.instances, func(a, b world.Instance) int { return a.ID.Compare(b.ID) })

	if len(p.instances) == 0 {
		// Nothing depends on a prefab file any more.
		if d.root == "" {
			p.source = d.prefabs
		}
		return p, nil
	}
	var err error
	if p.files, p.source, err = d.freshPrefabs(); err != nil {
		return nil, err
	}
	next := Document{w: d.w, original: &world.Scene{Instances: p.instances}}
	flat, err := next.expand(p.source, st.Types())
	if p.files != nil && p.files.err != nil {
		return nil, p.files.err
	}
	if err != nil {
		return nil, err
	}
	p.leaves = next.leaves
	if p.touched == nil {
		p.touched = map[core.FieldRef]bool{}
	}
	for _, e := range flat.Entities {
		l, ok := p.leaves[e.ID]
		if !ok || !coming[p.instances[l.instance].ID] {
			continue
		}
		if _, taken := st.Lookup(e.ID); taken && !leaving[e.ID] && !out[e.ID] {
			return nil, core.Codef(core.CodeConflict, "replace conflict at %s", e.ID)
		}
		p.in = append(p.in, e)
	}
	return p, nil
}

// use makes the planned instances the document's own and returns how to go
// back.
func (d *Document) useInstances(p *instanceSwap) (back func()) {
	instances, leaves, touched, files, source := d.original.Instances, d.leaves, d.touched, d.files, d.prefabs
	d.original.Instances, d.leaves, d.touched, d.files, d.prefabs = p.instances, p.leaves, p.touched, p.files, p.source
	return func() {
		d.original.Instances, d.leaves, d.touched, d.files, d.prefabs = instances, leaves, touched, files, source
	}
}

// stampInstances gives members that came a new revision, as applyStamped
// does for whole objects. The writes change nothing, so they must not count
// as changes of the instance.
func (d *Document) stampInstances(in []world.SceneEntity, batch *core.Batch) error {
	if len(in) == 0 {
		return nil
	}
	d.refreshing = true
	defer func() { d.refreshing = false; d.changes = nil }()
	return d.applyStamped(&world.Scene{Entities: in}, &core.Batch{Author: batch.Author, Label: batch.Label})
}

// exchange takes objects and whole instances out, puts come in and applies
// commands to what stays, as one undo step.
func (d *Document) exchange(label string, out, outInstances []uuid.UUID, come *world.Scene, commands []core.Command) error {
	st, _ := world.StoreOf(d.w)
	gone := &world.Scene{}
	if len(out) > 0 {
		var err error
		if gone, err = d.capture(out); err != nil {
			return err
		}
	}
	var err error
	if gone.Instances, err = d.collapsed(outInstances); err != nil {
		return err
	}
	if come == nil {
		come = &world.Scene{}
	}
	r := record{Label: label}
	side := func(sc *world.Scene) ([]byte, *world.Scene, error) {
		if len(sc.Entities)+len(sc.Instances) == 0 {
			return nil, sc, nil
		}
		sc.Sort()
		data, err := world.MarshalScene(sc, st.Types())
		if err != nil {
			return nil, nil, err
		}
		// Work with what the journal holds, so that redo does the same.
		sc, err = world.ParseScene(data, st.Types(), world.SceneMigrations())
		return data, sc, err
	}
	if r.Replaced, gone, err = side(gone); err != nil {
		return err
	}
	if r.Entities, come, err = side(come); err != nil {
		return err
	}
	if !r.structural() {
		return core.Codef(core.CodeNotFound, "no entity to take out")
	}
	batch := &core.Batch{Label: label, Author: core.Author{Kind: core.AuthorEditor}, Commands: commands}
	if err := d.swap(gone, come, batch); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendFields(r)
}

// AddInstances places prefabs in the scene as one undo step. Every instance
// needs its own new ID; its parent, if any, is an object of the scene.
func (d *Document) AddInstances(label string, instances []world.Instance) error {
	if len(instances) == 0 {
		return errors.New("nothing to add")
	}
	st, _ := world.StoreOf(d.w)
	for _, in := range instances {
		if in.ID == (uuid.UUID{}) {
			return errors.New("a prefab instance needs an ID")
		}
		if in.Parent != (uuid.UUID{}) {
			if _, ok := st.Lookup(in.Parent); !ok {
				return core.Codef(core.CodeNotFound, "entity %s does not exist", in.Parent)
			}
		}
	}
	return d.exchange(label, nil, nil, &world.Scene{Instances: slices.Clone(instances)}, nil)
}

// ReplaceWithInstances puts prefabs in the scene in place of objects, as one
// undo step. A prefab that is replaced has to go as a whole.
func (d *Document) ReplaceWithInstances(label string, gone []uuid.UUID, instances []world.Instance) error {
	own, whole, err := d.wholeInstances(gone)
	if err != nil {
		return err
	}
	return d.exchange(label, own, whole, &world.Scene{Instances: slices.Clone(instances)}, nil)
}

// errPartOfPrefab refuses to take one object out of an instance.
var errPartOfPrefab = errors.New("this object is part of a prefab: select the whole prefab")

// wholeInstances splits a set of objects of the scene into its own objects
// and the prefab instances the set covers in full. It refuses a set that
// covers an instance only in part.
func (d *Document) wholeInstances(ids []uuid.UUID) (own, instances []uuid.UUID, err error) {
	taken := make(map[uuid.UUID]int)
	for _, id := range ids {
		if in, _, ok := d.InstanceOf(id); ok {
			taken[in]++
		} else {
			own = append(own, id)
		}
	}
	for in, n := range taken {
		if n != len(d.InstanceMembers(in)) {
			return nil, nil, errPartOfPrefab
		}
		instances = append(instances, in)
	}
	slices.SortFunc(instances, uuid.UUID.Compare)
	return own, instances, nil
}

// CopyInstance returns a prefab instance as it is now, with a new ID, to be
// added with AddInstances. move changes the place of its root.
func (d *Document) CopyInstance(instance uuid.UUID, move func([3]float32) [3]float32) (world.Instance, error) {
	list, err := d.collapsed([]uuid.UUID{instance})
	if err != nil {
		return world.Instance{}, err
	}
	sc := world.Scene{Instances: list}
	if _, err := sc.RemintChecked(uuid.NewV7, nil); err != nil {
		return world.Instance{}, err
	}
	st, _ := world.StoreOf(d.w)
	for _, id := range d.InstanceMembers(instance) {
		l := d.leaves[id]
		if root, _ := d.PrefabRoot(id); root != id || l.base == nil {
			continue
		}
		obj, _ := st.Lookup(id)
		if t, ok := st.Get(obj, world.TransformComponentID).(*world.Transform); ok {
			SetOverride(&sc.Instances[0], l.base.ID, "world.transform", "position", core.Vec3Value(move(t.Position)))
		}
	}
	return sc.Instances[0], nil
}

// SetOverride sets one field of a member of an instance that is not in a
// scene yet.
func SetOverride(in *world.Instance, member uuid.UUID, component, field string, v core.Value) {
	in.Overrides = slices.DeleteFunc(slices.Clone(in.Overrides), func(o world.Override) bool {
		return o.Entity == member && o.Component == component && o.Field == field
	})
	in.Overrides = append(in.Overrides, world.Override{Entity: member, Component: component, Field: field, Value: v})
}
