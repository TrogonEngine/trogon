//go:build agentapi

package agentapi

import (
	"cmp"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Entities is what the agent API needs from one world's entity storage:
// the seam to the world plugin. [storeEntities] implements it over a
// contracts/world store; [memEntities] is the stand-in for an App without
// one (see [Config.Entities]).
//
// Field writes go through the world's [core.CommandBus], which reaches
// the store as its [core.CommandTarget]; structural changes (spawn,
// despawn, components, hierarchy) are not commands yet in core, so the
// API calls them directly, inside the same app.Do thunk, and undoes them
// itself if the batch fails.
//
// Every method is called on the goroutine that drives the App.
type Entities interface {
	core.CommandTarget

	// Len returns the number of entities.
	Len() int
	// Each calls fn for every entity in ascending UUID order until fn
	// returns false. fn must not change the store.
	Each(fn func(id uuid.UUID) bool)
	// Has reports whether the entity exists.
	Has(id uuid.UUID) bool
	// Parent returns the entity's parent, or the nil UUID for a root.
	Parent(id uuid.UUID) uuid.UUID
	// Name returns the entity's name: untrusted text.
	Name(id uuid.UUID) string
	// Components returns the entity's components in ascending ID order.
	Components(id uuid.UUID) []core.ComponentID

	// Spawn creates an entity with no components under parent (the nil
	// UUID for a root) at revision rev. The parent must exist.
	Spawn(id, parent uuid.UUID, name string, rev uint64) error
	// Despawn removes one entity. The caller has despawned its children,
	// so it need not look for any.
	Despawn(id uuid.UUID) error
	// AddComponent adds a component with every field at its default.
	AddComponent(id uuid.UUID, c core.ComponentID) error
	// RemoveComponent removes a component.
	RemoveComponent(id uuid.UUID, c core.ComponentID) error
	// SetParent moves the entity under parent (the nil UUID for a root).
	// The caller has checked for cycles.
	SetParent(id, parent uuid.UUID) error
}

// memEntities is the stand-in store for an App without a world plugin:
// entities in a map, kept in UUID order, with field values as core.Values.
// It serves the world's command bus and feeds the state hash.
type memEntities struct {
	reg     *core.SchemaRegistry
	ordered []*memEntity // by UUID, points to the same entities as byID
	byID    map[uuid.UUID]*memEntity
	ncomp   int
}

type memEntity struct {
	id     uuid.UUID
	parent uuid.UUID
	name   string
	rev    uint64
	comps  []memComponent // sorted by ID
}

type memComponent struct {
	id     core.ComponentID
	fields []core.Value // parallel to the schema's fields
}

func newMemEntities(reg *core.SchemaRegistry) *memEntities {
	return &memEntities{reg: reg, byID: make(map[uuid.UUID]*memEntity)}
}

func (m *memEntities) Len() int { return len(m.ordered) }

func (m *memEntities) Each(fn func(uuid.UUID) bool) {
	for _, e := range m.ordered {
		if !fn(e.id) {
			return
		}
	}
}

// ReferenceKind also protects headless worlds backed by the in-memory target.
func (m *memEntities) ReferenceKind(id uuid.UUID) string {
	if m.Has(id) {
		return "entity"
	}
	return ""
}

func (m *memEntities) Has(id uuid.UUID) bool { _, ok := m.byID[id]; return ok }

func (m *memEntities) Parent(id uuid.UUID) uuid.UUID {
	if e := m.byID[id]; e != nil {
		return e.parent
	}
	return uuid.UUID{}
}

func (m *memEntities) Name(id uuid.UUID) string {
	if e := m.byID[id]; e != nil {
		return e.name
	}
	return ""
}

func (m *memEntities) Components(id uuid.UUID) []core.ComponentID {
	e := m.byID[id]
	if e == nil {
		return nil
	}
	out := make([]core.ComponentID, len(e.comps))
	for i := range e.comps {
		out[i] = e.comps[i].id
	}
	return out
}

func (m *memEntities) entity(id uuid.UUID) (*memEntity, error) {
	e := m.byID[id]
	if e == nil {
		return nil, core.Codef(core.CodeNotFound, "entity %s does not exist", id)
	}
	return e, nil
}

func (m *memEntities) index(id uuid.UUID) int {
	i, _ := slices.BinarySearchFunc(m.ordered, id, func(e *memEntity, id uuid.UUID) int { return e.id.Compare(id) })
	return i
}

func (m *memEntities) Spawn(id, parent uuid.UUID, name string, rev uint64) error {
	if id == (uuid.UUID{}) {
		return core.Codef(core.CodeInvalid, "nil entity ID")
	}
	if m.Has(id) {
		return core.Codef(core.CodeConflict, "entity %s already exists", id)
	}
	if parent != (uuid.UUID{}) && !m.Has(parent) {
		return core.Codef(core.CodeNotFound, "parent %s does not exist", parent)
	}
	e := &memEntity{id: id, parent: parent, name: name, rev: rev}
	m.ordered = slices.Insert(m.ordered, m.index(id), e)
	m.byID[id] = e
	return nil
}

func (m *memEntities) Despawn(id uuid.UUID) error {
	if _, err := m.entity(id); err != nil {
		return err
	}
	i := m.index(id)
	m.ordered = slices.Delete(m.ordered, i, i+1)
	delete(m.byID, id)
	return nil
}

func (m *memEntities) component(e *memEntity, c core.ComponentID) (int, bool) {
	return slices.BinarySearchFunc(e.comps, c, func(x memComponent, c core.ComponentID) int { return cmp.Compare(x.id, c) })
}

func (m *memEntities) AddComponent(id uuid.UUID, c core.ComponentID) error {
	e, err := m.entity(id)
	if err != nil {
		return err
	}
	s, ok := m.reg.Component(c)
	if !ok {
		return core.Codef(core.CodeInvalid, "unknown component %d", c)
	}
	i, found := m.component(e, c)
	if found {
		return core.Codef(core.CodeConflict, "entity %s already has component %q", id, s.Name)
	}
	fields := make([]core.Value, len(s.Fields))
	for j := range s.Fields {
		f := &s.Fields[j]
		if f.Kind == core.KindArray {
			a, err := core.NewArray(f.Element, nil)
			if err != nil {
				return err
			}
			fields[j] = core.ArrayValue(a)
		} else {
			fields[j] = defaultValue(f)
		}
	}
	e.comps = slices.Insert(e.comps, i, memComponent{id: c, fields: fields})
	return nil
}

func (m *memEntities) RemoveComponent(id uuid.UUID, c core.ComponentID) error {
	e, err := m.entity(id)
	if err != nil {
		return err
	}
	i, found := m.component(e, c)
	if !found {
		return core.Codef(core.CodeNotFound, "entity %s has no component %d", id, c)
	}
	e.comps = slices.Delete(e.comps, i, i+1)
	return nil
}

func (m *memEntities) SetParent(id, parent uuid.UUID) error {
	e, err := m.entity(id)
	if err != nil {
		return err
	}
	if parent != (uuid.UUID{}) && !m.Has(parent) {
		return core.Codef(core.CodeNotFound, "parent %s does not exist", parent)
	}
	e.parent = parent
	return nil
}

// slot returns the storage of one field.
func (m *memEntities) slot(ref core.FieldRef) (*core.Value, error) {
	e, err := m.entity(ref.Entity)
	if err != nil {
		return nil, err
	}
	i, found := m.component(e, ref.Component)
	if !found {
		return nil, core.Codef(core.CodeNotFound, "entity %s has no component %d", ref.Entity, ref.Component)
	}
	s, _ := m.reg.Component(ref.Component)
	j, found := slices.BinarySearchFunc(s.Fields, ref.Field, func(f core.FieldSchema, id core.FieldID) int { return cmp.Compare(f.ID, id) })
	if !found || j >= len(e.comps[i].fields) {
		return nil, core.Codef(core.CodeNotFound, "component %d has no field %d", ref.Component, ref.Field)
	}
	return &e.comps[i].fields[j], nil
}

// ReadField implements [core.CommandTarget].
func (m *memEntities) ReadField(ref core.FieldRef) (core.Value, error) {
	p, err := m.slot(ref)
	if err != nil {
		return core.Value{}, err
	}
	return *p, nil
}

// WriteField implements [core.CommandTarget].
func (m *memEntities) WriteField(ref core.FieldRef, v core.Value) error {
	p, err := m.slot(ref)
	if err != nil {
		return err
	}
	*p = v
	return nil
}

// EntityRevision implements [core.CommandTarget].
func (m *memEntities) EntityRevision(id uuid.UUID) (uint64, error) {
	e, err := m.entity(id)
	if err != nil {
		return 0, err
	}
	return e.rev, nil
}

// SetEntityRevision implements [core.CommandTarget].
func (m *memEntities) SetEntityRevision(id uuid.UUID, rev uint64) error {
	e, err := m.entity(id)
	if err != nil {
		return err
	}
	e.rev = rev
	return nil
}

// hash feeds the state hash: every entity in UUID order with its parent,
// name, and the authored and runtime fields of its components in ID
// order. Editor and derived fields are not simulation state.
func (m *memEntities) hash(h *core.StateHasher) {
	h.Uint64(uint64(len(m.ordered)))
	for _, e := range m.ordered {
		h.UUID(e.id)
		h.UUID(e.parent)
		h.String(e.name)
		h.Uint64(uint64(len(e.comps)))
		for i := range e.comps {
			c := &e.comps[i]
			h.Uint32(uint32(c.id))
			s, _ := m.reg.Component(c.id)
			for j := range c.fields {
				if j < len(s.Fields) && core.HashedClasses.Has(s.Fields[j].Class) {
					h.Value(c.fields[j])
				}
			}
		}
	}
}

// defaultValue is a field's value in a component that was just added: zero
// of its kind (the identity for a quaternion), moved into its range.
func defaultValue(f *core.FieldSchema) core.Value {
	switch f.Kind {
	case core.KindBool:
		return core.BoolValue(false)
	case core.KindInt:
		return core.IntValue(int64(clampRange(f, 0)))
	case core.KindUint:
		return core.UintValue(uint64(clampRange(f, 0)))
	case core.KindFloat32:
		return core.Float32Value(float32(clampRange(f, 0)))
	case core.KindFloat64:
		return core.Float64Value(clampRange(f, 0))
	case core.KindVec2:
		x := float32(clampRange(f, 0))
		return core.Vec2Value([2]float32{x, x})
	case core.KindVec3:
		x := float32(clampRange(f, 0))
		return core.Vec3Value([3]float32{x, x, x})
	case core.KindVec4:
		x := float32(clampRange(f, 0))
		return core.Vec4Value([4]float32{x, x, x, x})
	case core.KindQuat:
		return core.QuatValue([4]float32{0, 0, 0, 1})
	case core.KindUUID:
		return core.UUIDValue(uuid.UUID{})
	case core.KindText:
		return core.TextValue(0)
	}
	return core.Value{}
}

func clampRange(f *core.FieldSchema, x float64) float64 {
	if f.HasMin && x < f.Min {
		x = f.Min
	}
	if f.HasMax && x > f.Max {
		x = f.Max
	}
	return x
}
