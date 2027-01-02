package document

import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// PrefabRoot returns the root of the prefab instance id belongs to in this
// document: its topmost ancestor that is still a member of the same
// instance. For a prefab with one root that is the instance root; for a
// prefab with several, the root of id's subtree; when an override removes
// the root, its rehomed children are roots of their own. Entities the
// instance adds belong to it while they hang from one of its members. ok
// is false for an entity of the scene itself. Agent captures report it as
// a box's prefab_root (blueprint §15.9).
func (d *Document) PrefabRoot(id uuid.UUID) (root uuid.UUID, ok bool) {
	l, found := d.leaves[id]
	if !found || l.instance >= len(d.original.Instances) {
		return uuid.UUID{}, false
	}
	in := &d.original.Instances[l.instance]
	cur := id
	for range len(d.leaves) {
		parent, ok := d.memberParent(in, l.instance, cur)
		if !ok {
			break
		}
		cur = parent
	}
	return cur, true
}

// memberParent returns the parent of member id when that parent is a
// member of the same instance.
func (d *Document) memberParent(in *world.Instance, instance int, id uuid.UUID) (uuid.UUID, bool) {
	var comps []world.SceneComponent
	if l := d.leaves[id]; l.base != nil {
		comps = l.base.Components
	} else {
		for i := range in.Added {
			if in.Added[i].ID == id {
				comps = in.Added[i].Components
				break
			}
		}
	}
	p, ok := parentOf(comps)
	if !ok {
		return uuid.UUID{}, false
	}
	// Prefab-space parents (of base entities, and of added entities that
	// hang from a prefab entity) map through the instance's SubID; an
	// added entity's parent may also be another added entity.
	for _, cand := range []uuid.UUID{world.SubID(in.ID, p), p} {
		if l, ok := d.leaves[cand]; ok && l.instance == instance {
			return cand, true
		}
	}
	return uuid.UUID{}, false
}

func parentOf(comps []world.SceneComponent) (uuid.UUID, bool) {
	for _, c := range comps {
		if c.Name == "world.parent" && len(c.Fields) > 0 {
			p := c.Fields[0].Value.UUID()
			return p, p != (uuid.UUID{})
		}
	}
	return uuid.UUID{}, false
}
