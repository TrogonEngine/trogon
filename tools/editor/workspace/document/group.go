package document

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Group puts the entities ids under a new empty one called name, as one undo
// step, and returns it. Everything stays where it is in the world. An entity
// that already hangs from another one of ids keeps that parent. The group
// goes under the parent that all of them share, or else to the top level.
func (d *Document) Group(name string, ids []uuid.UUID) (uuid.UUID, error) {
	st, _ := world.StoreOf(d.w)
	text, err := core.NewText(name)
	if err != nil {
		return uuid.UUID{}, err
	}
	picked := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		picked[id] = true
	}
	var roots []uuid.UUID
	for _, id := range ids {
		if slices.Contains(roots, id) || below(st, id, picked) {
			continue
		}
		if err := d.canRehang(st, id); err != nil {
			return uuid.UUID{}, err
		}
		roots = append(roots, id)
	}
	if len(roots) == 0 {
		return uuid.UUID{}, errors.New("select an object first")
	}
	parent := parentID(st, roots[0])
	for _, id := range roots[1:] {
		if parentID(st, id) != parent {
			parent = uuid.UUID{}
			break
		}
	}
	if obj, ok := st.Lookup(parent); !ok {
		parent = uuid.UUID{} // none, or one that is missing and reads as none
	} else if isLocked(st, obj) {
		return uuid.UUID{}, errors.New("the parent is locked")
	}

	// The middle, in the space of the parent. A rounded one adds and
	// subtracts without error at the usual sizes.
	shared := parent != (uuid.UUID{})
	var middle mgl32.Vec3
	for _, id := range roots {
		obj, _ := st.Lookup(id)
		p := st.Get(obj, world.TransformComponentID).(*world.Transform).Position
		if !shared {
			pose, _ := world.WorldTransform(st, obj)
			p = pose.Position
		}
		middle = middle.Add(p.Mul(1 / float32(len(roots))))
	}
	for i, v := range middle {
		middle[i] = float32(math.Round(float64(v)*64) / 64)
	}

	group := world.SceneEntity{ID: uuid.NewV7(), Components: []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(text)}}},
		{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(middle)}}},
	}}
	if shared {
		group.Components = append(group.Components, parentComponent(parent))
	}
	put, err := d.Capture(roots)
	if err != nil {
		return uuid.UUID{}, err
	}
	pose := world.IdentityGlobal()
	pose.Position = middle
	for i := range put {
		obj, _ := st.Lookup(put[i].ID)
		local := *st.Get(obj, world.TransformComponentID).(*world.Transform)
		if shared || parentID(st, put[i].ID) == (uuid.UUID{}) {
			local.Position = local.Position.Sub(middle)
		} else {
			at, _ := world.WorldTransform(st, obj)
			if local, _, err = world.KeepWorld(pose, at); err != nil {
				return uuid.UUID{}, err
			}
		}
		rehang(&put[i], group.ID, local)
	}
	return group.ID, d.restructure(append(put, group), nil, &core.Batch{Label: "Group", Author: core.Author{Kind: core.AuthorEditor}}, record{Label: "Group"})
}

// CanUngroup says why the entity id is not a group that can go: it must have
// children, and nothing of its own but a name and a place.
func (d *Document) CanUngroup(id uuid.UUID) error {
	st, _ := world.StoreOf(d.w)
	if err := d.canRehang(st, id); err != nil {
		return err
	}
	es, err := d.Capture([]uuid.UUID{id})
	if err != nil {
		return err
	}
	for _, c := range es[0].Components {
		switch c.Name {
		case "world.name", "world.transform", "world.parent", "world.sibling_order", "world.editor_info":
		default:
			return errors.New("this object is more than a group: move its children out instead")
		}
	}
	for i := range st.Len() {
		if p, ok := st.Get(st.At(i), world.ParentComponentID).(*world.Parent); ok && p.Entity == id {
			return nil
		}
	}
	return errors.New("this object has no children")
}

// Ungroup removes the groups ids and hangs their children from the parent of
// each group, as one undo step. It returns the children, which stay where
// they are in the world. Like Delete, it changes nothing while something in
// the project refers to a group.
func (d *Document) Ungroup(ids []uuid.UUID) ([]uuid.UUID, error) {
	st, _ := world.StoreOf(d.w)
	gone := make(map[uuid.UUID]bool, len(ids))
	var out []uuid.UUID
	for _, id := range ids {
		if gone[id] {
			continue
		}
		if err := d.CanUngroup(id); err != nil {
			return nil, err
		}
		gone[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, errors.New("select a group first")
	}
	index, _, err := d.references()
	if err != nil {
		return nil, err
	}
	for _, id := range out {
		if refs := index.RefsTo(id); len(refs) > 0 {
			return nil, fmt.Errorf("another object uses this group in %s", refs[0].Component)
		}
	}
	var children []uuid.UUID
	for i := range st.Len() {
		id := st.ID(st.At(i))
		if gone[id] || !gone[parentID(st, id)] {
			continue
		}
		if err := d.canRehang(st, id); err != nil {
			return nil, err
		}
		children = append(children, id)
	}
	put, err := d.Capture(children)
	if err != nil {
		return nil, err
	}
	for i := range put {
		obj, _ := st.Lookup(put[i].ID)
		local := *st.Get(obj, world.TransformComponentID).(*world.Transform)
		parent, plain := parentID(st, put[i].ID), true
		// A group in a group: go up to the first one that stays. Loops end
		// too, as each group is passed once.
		for range out {
			if !gone[parent] {
				break
			}
			g, _ := st.Lookup(parent)
			t := st.Get(g, world.TransformComponentID).(*world.Transform)
			plain = plain && t.Rotation == mgl32.QuatIdent() && t.Scale == mgl32.Vec3{1, 1, 1}
			local.Position = local.Position.Add(t.Position)
			parent = parentID(st, parent)
		}
		if gone[parent] {
			return nil, errors.New("these objects hold each other")
		}
		if !plain {
			at, _ := world.WorldTransform(st, obj)
			pose := world.IdentityGlobal()
			if p, ok := st.Lookup(parent); ok {
				if g, ok := world.WorldTransform(st, p); ok {
					pose = g
				}
			}
			if local, _, err = world.KeepWorld(pose, at); err != nil {
				return nil, err
			}
		}
		rehang(&put[i], parent, local)
	}
	return children, d.restructure(put, out, &core.Batch{Label: "Ungroup", Author: core.Author{Kind: core.AuthorEditor}}, record{Label: "Ungroup"})
}

// canRehang says why the entity id cannot get another parent.
func (d *Document) canRehang(st world.Store, id uuid.UUID) error {
	obj, ok := st.Lookup(id)
	switch {
	case !ok:
		return errors.New("the object is gone")
	case d.IsInstance(id):
		return errors.New("this object belongs to a prefab")
	case !st.Has(obj, world.TransformComponentID):
		return errors.New("this object has no place in the world")
	case isLocked(st, obj):
		return errors.New("this object is locked")
	}
	return nil
}

// below reports whether an ancestor of id is in set.
func below(st world.Store, id uuid.UUID, set map[uuid.UUID]bool) bool {
	for range st.Len() { // not more, should the parents form a loop
		if id = parentID(st, id); id == (uuid.UUID{}) {
			return false
		}
		if set[id] {
			return true
		}
	}
	return false
}

func isLocked(st world.Store, obj world.Entity) bool {
	info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo)
	return ok && info.Locked
}

func parentID(st world.Store, id uuid.UUID) uuid.UUID {
	if obj, ok := st.Lookup(id); ok {
		if p, ok := st.Get(obj, world.ParentComponentID).(*world.Parent); ok {
			return p.Entity
		}
	}
	return uuid.UUID{}
}

func parentComponent(id uuid.UUID) world.SceneComponent {
	return world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(id)}}}
}

// rehang gives a captured entity another parent, or none, and the transform
// that goes with it.
func rehang(e *world.SceneEntity, parent uuid.UUID, local world.Transform) {
	e.Components = slices.DeleteFunc(e.Components, func(c world.SceneComponent) bool { return c.Name == "world.parent" })
	if parent != (uuid.UUID{}) {
		e.Components = append(e.Components, parentComponent(parent))
	}
	for _, f := range local.Schema().Fields {
		v, _ := local.GetField(f.ID)
		setEntityField(e, "world.transform", f.ID, v)
	}
}
