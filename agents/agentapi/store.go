//go:build agentapi

package agentapi

import (
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// storeEntities is the adapter from [Entities] to a world plugin's store
// (contracts/world): the API's view of a world whose entities live in a
// [world.Store].
//
// The API treats an entity's parent and name as properties of the entity,
// set by spawn and reparent; the store keeps them as the components
// world.parent and world.name. The adapter maps one onto the other and
// hides those two components from [storeEntities.Components], and the API
// refuses to add, remove or set them directly (see [propertyComponent]):
// a direct write to world.parent would skip the cycle check.
//
// The store is the world's command target already (the world plugin sets
// it), so field writes from the command bus and from this adapter land in
// the same place.
//
// Undo keeps the two components as they are stored ([properties]), since
// the parent and name of the API do not tell a link to an entity that is
// gone, or an empty name, from none.
type storeEntities struct {
	s      world.Store
	target core.CommandTarget
}

// newStoreEntities returns the adapter for the store of w. The store must
// also be a [core.CommandTarget], as the world plugin's is.
func newStoreEntities(w *core.World) (*storeEntities, error) {
	s, ok := world.StoreOf(w)
	if !ok {
		return nil, core.Codef(core.CodeInternal, "agentapi: world %q has no world.Store resource", w.Name())
	}
	t, ok := s.(core.CommandTarget)
	if !ok {
		return nil, core.Codef(core.CodeInternal, "agentapi: the world store %T is not a core.CommandTarget", s)
	}
	return &storeEntities{s: s, target: t}, nil
}

// propertyComponent reports whether c is a component the API shows as an
// entity property instead: world.parent (the parent) and world.name (the
// name).
func propertyComponent(c core.ComponentID) bool {
	return c == world.ParentComponentID || c == world.NameComponentID
}

func (a *storeEntities) Len() int { return a.s.Len() }

func (a *storeEntities) Each(fn func(uuid.UUID) bool) {
	for i := range a.s.Len() {
		if !fn(a.s.ID(a.s.At(i))) {
			return
		}
	}
}

func (a *storeEntities) Has(id uuid.UUID) bool { _, ok := a.s.Lookup(id); return ok }

// ReferenceKind lets batch preflight see the same project asset types as
// the command bus, without making a resolver mandatory for every store.
func (a *storeEntities) ReferenceKind(id uuid.UUID) string {
	if r, ok := a.target.(core.ReferenceResolver); ok {
		return r.ReferenceKind(id)
	}
	if a.Has(id) {
		return "entity"
	}
	return ""
}

// Parent returns the parent the entity links to, or the nil UUID for a
// root. A link to an entity that does not exist reads as none, as the
// store's hierarchy treats it (blueprint §15.7).
func (a *storeEntities) Parent(id uuid.UUID) uuid.UUID {
	p := a.parentLink(id)
	if p == (uuid.UUID{}) || !a.Has(p) {
		return uuid.UUID{}
	}
	return p
}

// parentLink returns the stored parent link, whether or not that entity
// exists.
func (a *storeEntities) parentLink(id uuid.UUID) uuid.UUID {
	e, ok := a.s.Lookup(id)
	if !ok {
		return uuid.UUID{}
	}
	if p, _ := a.s.Get(e, world.ParentComponentID).(*world.Parent); p != nil {
		return p.Entity
	}
	return uuid.UUID{}
}

func (a *storeEntities) Name(id uuid.UUID) string {
	e, ok := a.s.Lookup(id)
	if !ok {
		return ""
	}
	if n, _ := a.s.Get(e, world.NameComponentID).(*world.Name); n != nil {
		return n.Text.String()
	}
	return ""
}

func (a *storeEntities) Components(id uuid.UUID) []core.ComponentID {
	e, ok := a.s.Lookup(id)
	if !ok {
		return nil
	}
	types := a.s.Types()
	var out []core.ComponentID
	for i := range types.Len() { // ascending ID
		c := types.At(i).ID()
		if !propertyComponent(c) && a.s.Has(e, c) {
			out = append(out, c)
		}
	}
	return out
}

func (a *storeEntities) entity(id uuid.UUID) (world.Entity, error) {
	e, ok := a.s.Lookup(id)
	if !ok {
		return world.Entity{}, core.Codef(core.CodeNotFound, "entity %s does not exist", id)
	}
	return e, nil
}

// Spawn creates the entity, then its world.parent and world.name when it
// has a parent or a name. Everything that can fail is checked first, so a
// failed Spawn leaves the store unchanged.
func (a *storeEntities) Spawn(id, parent uuid.UUID, name string, rev uint64) error {
	if parent != (uuid.UUID{}) && !a.Has(parent) {
		return core.Codef(core.CodeNotFound, "parent %s does not exist", parent)
	}
	var text core.Text
	if name != "" {
		t, err := core.NewText(name)
		if err != nil {
			return err
		}
		text = t
	}
	e, err := a.s.Spawn(id)
	if err != nil {
		return err
	}
	if err := a.s.SetRevision(e, rev); err != nil {
		return a.undoSpawn(e, err)
	}
	if parent != (uuid.UUID{}) {
		p, err := a.s.Add(e, world.ParentComponentID)
		if err != nil {
			return a.undoSpawn(e, err)
		}
		p.(*world.Parent).Entity = parent
		a.s.HierarchyChanged()
	}
	if name != "" {
		n, err := a.s.Add(e, world.NameComponentID)
		if err != nil {
			return a.undoSpawn(e, err)
		}
		n.(*world.Name).Text = text
	}
	return nil
}

// undoSpawn destroys a half-made entity and returns err.
func (a *storeEntities) undoSpawn(e world.Entity, err error) error {
	_ = a.s.Destroy(e)
	return err
}

// Despawn removes one entity, which must have no children: no entity may
// link to it as its parent.
func (a *storeEntities) Despawn(id uuid.UUID) error {
	e, err := a.entity(id)
	if err != nil {
		return err
	}
	for i := range a.s.Len() {
		if a.parentLink(a.s.ID(a.s.At(i))) == id {
			return core.Codef(core.CodeInvalid, "entity %s still has children", id)
		}
	}
	return a.s.Destroy(e)
}

func (a *storeEntities) AddComponent(id uuid.UUID, c core.ComponentID) error {
	if propertyComponent(c) {
		return propertyError(c)
	}
	e, err := a.entity(id)
	if err != nil {
		return err
	}
	_, err = a.s.Add(e, c)
	return err
}

func (a *storeEntities) RemoveComponent(id uuid.UUID, c core.ComponentID) error {
	if propertyComponent(c) {
		return propertyError(c)
	}
	e, err := a.entity(id)
	if err != nil {
		return err
	}
	return a.s.Remove(e, c)
}

// SetParent sets the entity's world.parent, or removes it for a root.
func (a *storeEntities) SetParent(id, parent uuid.UUID) error {
	e, err := a.entity(id)
	if err != nil {
		return err
	}
	if parent == (uuid.UUID{}) {
		if a.s.Has(e, world.ParentComponentID) {
			return a.s.Remove(e, world.ParentComponentID)
		}
		return nil
	}
	if !a.Has(parent) {
		return core.Codef(core.CodeNotFound, "parent %s does not exist", parent)
	}
	p, _ := a.s.Get(e, world.ParentComponentID).(*world.Parent)
	if p == nil {
		q, err := a.s.Add(e, world.ParentComponentID)
		if err != nil {
			return err
		}
		p = q.(*world.Parent)
	}
	p.Entity = parent
	a.s.HierarchyChanged() // a write through a pointer
	return nil
}

// properties are an entity's property components as the store holds them;
// nil for one it does not have.
type properties struct {
	parent *world.Parent
	name   *world.Name
}

func (a *storeEntities) properties(id uuid.UUID) properties {
	var out properties
	if e, ok := a.s.Lookup(id); ok {
		if p, _ := a.s.Get(e, world.ParentComponentID).(*world.Parent); p != nil {
			out.parent = new(*p)
		}
		if n, _ := a.s.Get(e, world.NameComponentID).(*world.Name); n != nil {
			out.name = new(*n)
		}
	}
	return out
}

// restoreProperties puts back what properties returned. It does not check
// that the parent exists.
func (a *storeEntities) restoreProperties(id uuid.UUID, was properties) error {
	e, err := a.entity(id)
	if err != nil {
		return err
	}
	put := func(c core.ComponentID, had bool) (any, error) {
		switch {
		case !had && a.s.Has(e, c):
			return nil, a.s.Remove(e, c)
		case !had:
			return nil, nil
		case !a.s.Has(e, c):
			return a.s.Add(e, c)
		}
		return a.s.Get(e, c), nil
	}
	p, err := put(world.ParentComponentID, was.parent != nil)
	if err != nil {
		return err
	}
	if was.parent != nil {
		*p.(*world.Parent) = *was.parent
	}
	a.s.HierarchyChanged()
	n, err := put(world.NameComponentID, was.name != nil)
	if err != nil {
		return err
	}
	if was.name != nil {
		*n.(*world.Name) = *was.name
	}
	return nil
}

// ReadField implements [core.CommandTarget].
func (a *storeEntities) ReadField(ref core.FieldRef) (core.Value, error) {
	return a.target.ReadField(ref)
}

// WriteField implements [core.CommandTarget].
func (a *storeEntities) WriteField(ref core.FieldRef, v core.Value) error {
	return a.target.WriteField(ref, v)
}

// RestoreField implements [core.FieldRestorer].
func (a *storeEntities) RestoreField(ref core.FieldRef, v core.Value) error {
	if r, ok := a.target.(core.FieldRestorer); ok {
		return r.RestoreField(ref, v)
	}
	return a.target.WriteField(ref, v)
}

// EntityRevision implements [core.CommandTarget].
func (a *storeEntities) EntityRevision(id uuid.UUID) (uint64, error) {
	return a.target.EntityRevision(id)
}

// SetEntityRevision implements [core.CommandTarget].
func (a *storeEntities) SetEntityRevision(id uuid.UUID, rev uint64) error {
	return a.target.SetEntityRevision(id, rev)
}

// propertyError is the error for a direct change to a property component.
func propertyError(c core.ComponentID) error {
	if c == world.ParentComponentID {
		return core.Codef(core.CodeInvalid, "world.parent is the entity's parent: change it with reparent")
	}
	return core.Codef(core.CodeInvalid, "world.name is the entity's name: set it with spawn's name")
}
