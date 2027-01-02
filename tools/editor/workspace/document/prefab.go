package document

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Each leaf points to the fully resolved base in the outer prefab's
// coordinate space. Nested prefab IDs are retained inside that space.
type leaf struct {
	instance int
	base     *world.SceneEntity
}

func (d *Document) expand(src world.PrefabSource, types *world.Types) (*world.Scene, error) {
	if len(d.original.Instances) == 0 {
		return d.original, nil
	}
	if src == nil {
		return nil, fmt.Errorf("scene requires a prefab source")
	}
	d.leaves = make(map[uuid.UUID]leaf)
	d.touched = make(map[core.FieldRef]bool)
	bases := make(map[uuid.UUID]*world.Scene)
	for i, in := range d.original.Instances {
		base := bases[in.Prefab]
		if base == nil {
			p, ok := src(in.Prefab)
			if !ok {
				return nil, fmt.Errorf("missing prefab %s", in.Prefab)
			}
			var err error
			base, _, err = world.Expand(p, src, types)
			if err != nil {
				return nil, err
			}
			bases[in.Prefab] = base
		}
		for j := range base.Entities {
			obj := &base.Entities[j]
			if slices.Contains(in.Removed, obj.ID) {
				continue
			}
			d.leaves[world.SubID(in.ID, obj.ID)] = leaf{i, obj}
		}
		for _, a := range in.Added {
			d.leaves[a.ID] = leaf{instance: i}
		}
	}
	flat, _, err := world.Expand(d.original, src, types)
	return flat, err
}

func (d *Document) baseField(ref core.FieldRef) (core.Value, bool) {
	l, ok := d.leaves[ref.Entity]
	if !ok || l.base == nil {
		return core.Value{}, false
	}
	st, _ := world.StoreOf(d.w)
	ct, ok := st.Types().ByID(ref.Component)
	if !ok {
		return core.Value{}, false
	}
	for _, c := range l.base.Components {
		if c.Name != ct.Name() {
			continue
		}
		for _, f := range c.Fields {
			if f.ID == ref.Field {
				return f.Value, true
			}
		}
		return ct.GetField(ct.New(), ref.Field)
	}
	return core.Value{}, false
}

// Until reference overrides can be mapped back to their prefab-local IDs,
// refuse both individual UUIDs and lists of UUIDs at the same boundary.
func prefabReference(v core.Value) bool {
	return v.Kind() == core.KindUUID || v.Kind() == core.KindArray && v.Array().Element() == core.KindUUID
}

// Revert is itself a journaled edit, so undo restores the override.
func (d *Document) Revert(ref core.FieldRef) error {
	v, ok := d.baseField(ref)
	if !ok || prefabReference(v) {
		return fmt.Errorf("no revertible prefab value for %s", ref)
	}
	return d.Edit("Revert prefab field", core.SetField(ref.Entity, ref.Component, ref.Field, v))
}

func (d *Document) IsInstance(id uuid.UUID) bool { _, ok := d.leaves[id]; return ok }

func (d *Document) collapse(sc *world.Scene, st world.Store) error {
	sc.Instances = slices.Clone(d.original.Instances)
	if len(sc.Instances) == 0 {
		return nil
	}
	for i := range sc.Instances {
		in := &sc.Instances[i]
		in.Overrides = slices.Clone(in.Overrides)
	}
	sc.Entities = slices.DeleteFunc(sc.Entities, func(e world.SceneEntity) bool { return d.IsInstance(e.ID) })
	for ref, local := range d.touched {
		l := d.leaves[ref.Entity]
		base, ok := d.baseField(ref)
		if !ok || prefabReference(base) {
			return fmt.Errorf("unsupported prefab reference or added field %s", ref)
		}
		ct, _ := st.Types().ByID(ref.Component)
		f, _ := ct.Schema().Field(ref.Field)
		obj, ok := st.Lookup(ref.Entity)
		if !ok {
			return fmt.Errorf("missing prefab entity %s", ref.Entity)
		}
		value, ok := ct.GetField(st.Get(obj, ref.Component), ref.Field)
		if !ok {
			return fmt.Errorf("missing prefab value %s", ref)
		}
		in := &sc.Instances[l.instance]
		in.Overrides = slices.DeleteFunc(in.Overrides, func(o world.Override) bool {
			return o.Entity == l.base.ID && o.Component == ct.Name() && o.Field == f.Name
		})
		if local || value != base {
			in.Overrides = append(in.Overrides, world.Override{Entity: l.base.ID, Component: ct.Name(), Field: f.Name, Value: value})
		}
	}
	return nil
}
