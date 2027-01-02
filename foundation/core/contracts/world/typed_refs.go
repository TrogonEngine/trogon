package world

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// checkFields preflights values before the first spawn in Instantiate. The
// JSON reader and writer already validate individual values and only need
// the target and sibling order checks. Resolve both forward references and links to entities
// already in the receiving store. Keep a single catalog snapshot throughout
// the check. A missing asset or unloaded entity is still a repairable link.
func (sc *Scene) checkFields(types *Types, dst Store, classes core.ClassMask) error {
	index := types.assets.Load()
	var ids map[uuid.UUID]struct{}
	check := func(src uuid.UUID, name string, f *core.FieldSchema, v core.Value) error {
		if name == "world.sibling_order" && f != nil && f.ID == 1 && !validSiblingValue(v) {
			return fmt.Errorf("%w: %s invalid sibling order key", ErrScene, src)
		}
		if f == nil || f.Reference == "" {
			return nil
		}
		for id := range uuids(v) {
			if id == (uuid.UUID{}) {
				continue
			}
			var kind string
			if index != nil {
				kind = (*index)[id]
			}
			if f.Reference != "entity" {
				if ids == nil {
					ids = make(map[uuid.UUID]struct{}, len(sc.Entities))
					for i := range sc.Entities {
						ids[sc.Entities[i].ID] = struct{}{}
					}
					for _, in := range sc.Instances {
						for _, e := range in.Added {
							ids[e.ID] = struct{}{}
						}
					}
				}
				_, local := ids[id]
				if !local && dst != nil {
					_, local = dst.Lookup(id)
				}
				if local {
					kind = "entity"
				}
			}
			if kind != "" && kind != f.Reference {
				return fmt.Errorf("%w: %s %s.%s requires %s, got %s (%s)", ErrScene, src, name, f.Name, f.Reference, kind, id)
			}
		}
		return nil
	}
	checkEntities := func(es []SceneEntity) error {
		for i := range es {
			e := &es[i]
			for j := range e.Components {
				c := &e.Components[j]
				if !c.Known() {
					continue
				}
				var ct *ComponentType
				for _, field := range c.Fields {
					if dst == nil && c.Name != "world.sibling_order" && field.Value.Kind() != core.KindUUID && field.Value.Kind() != core.KindArray {
						continue
					}
					if ct == nil {
						var ok bool
						if ct, ok = types.ByName(c.Name); !ok {
							break
						}
					}
					fs, ok := ct.Schema().Field(field.ID)
					if dst != nil {
						if !ok {
							return fmt.Errorf("%w: entity %s: component %q has no field %d", ErrScene, e.ID, c.Name, field.ID)
						}
						if !fs.Class.Persisted() || !classes.Has(fs.Class) {
							return fmt.Errorf("%w: entity %s: %w", ErrScene, e.ID, core.ClassNotStored(c.Name, field.ID, fs.Class))
						}
						if err := fs.ValidateValue(field.Value); err != nil {
							return fmt.Errorf("%w: entity %s: component %q: %w", ErrScene, e.ID, c.Name, err)
						}
					}
					if err := check(e.ID, c.Name, fs, field.Value); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := checkEntities(sc.Entities); err != nil {
		return err
	}
	for i := range sc.Instances {
		if err := checkEntities(sc.Instances[i].Added); err != nil {
			return err
		}
		for _, o := range sc.Instances[i].Overrides {
			if ct, ok := types.ByName(o.Component); ok && o.Raw == nil {
				if err := check(o.Entity, o.Component, fieldByName(ct.Schema(), o.Field), o.Value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
