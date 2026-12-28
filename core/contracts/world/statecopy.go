package world

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/core"
)

// StateCopy holds the entities of a store in memory with every stored field
// bit for bit. [AppendWorld] writes floats in canonical form, with -0 as +0,
// and atan2 or a division tells the two apart: a tick that is played again
// needs the values it had. The zero StateCopy is empty and ready to use.
type StateCopy struct {
	mask     core.ClassMask
	spawns   uint64
	entities []copiedEntity
	types    []*ComponentType
	values   []core.Value // of the fields the mask stores, in schema order
}

type copiedEntity struct {
	id         uuid.UUID
	components int
}

// Take replaces what c holds with the entities of s and their fields whose
// class is in m. It allocates only when c grows.
func (c *StateCopy) Take(s Store, m core.ClassMask) {
	c.mask, c.spawns = m, s.SpawnCounter()
	c.entities, c.types, c.values = c.entities[:0], c.types[:0], c.values[:0]
	types := s.Types()
	rd := newComponentReader(s, m)
	for i := range s.Len() {
		e, id := rd.entity(i)
		before := len(c.types)
		for j := rd.next(0); j < types.Len(); j = rd.next(j + 1) {
			ct := types.At(j)
			p := rd.get(e, j, ct)
			if p == nil {
				continue
			}
			c.types = append(c.types, ct)
			for k := range ct.schema.Fields {
				if f := &ct.schema.Fields[k]; copied(f, m) {
					v, _ := ct.GetField(p, f.ID)
					c.values = append(c.values, v)
				}
			}
		}
		c.entities = append(c.entities, copiedEntity{id, len(c.types) - before})
	}
}

// Restore puts the entities back into s, which must be empty and have the
// component types of the store they came from, and propagates the hierarchy.
// Fields that are not stored get their defaults, as after [LoadWorld].
func (c *StateCopy) Restore(s Store) error {
	if s.Len() != 0 {
		return fmt.Errorf("%w: StateCopy.Restore needs an empty store", ErrSnapshot)
	}
	types, values := c.types, c.values
	for _, ce := range c.entities {
		e, err := s.Spawn(ce.id)
		if err != nil {
			return err
		}
		for _, ct := range types[:ce.components] {
			p := s.Get(e, ct.ID())
			if p == nil {
				if p, err = s.Add(e, ct.ID()); err != nil {
					return err
				}
			}
			for k := range ct.schema.Fields {
				f := &ct.schema.Fields[k]
				if !copied(f, c.mask) {
					continue
				}
				// Not ComponentType.SetField: a system may have left a value
				// there that an edit could not.
				if err := ct.ops.set(p, f.ID, values[0]); err != nil {
					return err
				}
				values = values[1:]
			}
		}
		types = types[ce.components:]
	}
	s.SetSpawnCounter(c.spawns)
	s.HierarchyChanged()
	s.Propagate()
	return nil
}

func copied(f *core.FieldSchema, m core.ClassMask) bool {
	return f.Class.Persisted() && m.Has(f.Class)
}
