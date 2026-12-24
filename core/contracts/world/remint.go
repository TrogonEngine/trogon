package world

import (
	"maps"
	"slices"
	"uuid"
)

// Remint gives the scene's entities and prefab instances new IDs and
// remaps the references inside the scene to them, for a scene file that
// is duplicated (blueprint §15.7: "assets.duplicate mints new IDs"; rule
// K8: on copy, paste, duplicate or Eject, mint new IDs and remap
// references inside the copied set). mint returns each new ID.
//
// What gets a new ID: every entity, every prefab instance, and every
// entity an instance adds. What is remapped: every UUID-valued field
// (world.parent and any other entity reference) of the scene's entities,
// of the entities instances add, and of override values, plus instance
// parents, whenever it names an entity or instance of the scene.
// References to an entity inside a prefab instance use a derived ID
// ([SubID] of the instance and the entity's ID in the prefab); those are
// remapped too for the prefab entity IDs prefabIDs returns for an
// instance's prefab (nil, or a prefab it does not know, leaves them as
// they are). Components of types this build does not know (kept as raw
// JSON) are not looked into. IDs in prefab space (an override's or a removal's entity, an
// added entity's parent inside the prefab) are not the scene's and stay.
//
// It returns the old-to-new map of the IDs it minted. The scene is sorted
// again afterwards. If array storage is exhausted it returns nil, leaving
// the scene unchanged. Use [Scene.RemintChecked] for the cause.
func (sc *Scene) Remint(mint func() uuid.UUID, prefabIDs func(prefab uuid.UUID) ([]uuid.UUID, bool)) map[uuid.UUID]uuid.UUID {
	ids, _ := sc.RemintChecked(mint, prefabIDs)
	return ids
}

// RemintChecked is like [Scene.Remint] but reports an array quota error.
// Stage ID changes and new immutable arrays before publishing either.
func (scene *Scene) RemintChecked(mint func() uuid.UUID, prefabIDs func(prefab uuid.UUID) ([]uuid.UUID, bool)) (map[uuid.UUID]uuid.UUID, error) {
	sc := Scene{Entities: cloneEntities(scene.Entities), Instances: slices.Clone(scene.Instances), Links: maps.Clone(scene.Links)}
	for i := range sc.Instances {
		in := &sc.Instances[i]
		in.Added = cloneEntities(in.Added)
		in.Overrides = slices.Clone(in.Overrides)
		in.Removed = slices.Clone(in.Removed)
	}
	ids := map[uuid.UUID]uuid.UUID{}
	fresh := func(old uuid.UUID) uuid.UUID {
		n := mint()
		ids[old] = n
		return n
	}
	for i := range sc.Entities {
		sc.Entities[i].ID = fresh(sc.Entities[i].ID)
	}
	type inst struct{ old, new uuid.UUID }
	var renamed []inst
	for i := range sc.Instances {
		in := &sc.Instances[i]
		old := in.ID
		in.ID = fresh(old)
		renamed = append(renamed, inst{old, in.ID})
		for j := range in.Added {
			in.Added[j].ID = fresh(in.Added[j].ID)
		}
	}
	// Derived IDs of entities inside the renamed instances.
	refs := make(map[uuid.UUID]uuid.UUID, len(ids))
	for o, n := range ids {
		refs[o] = n
	}
	if prefabIDs != nil {
		for i, r := range renamed {
			inPrefab, ok := prefabIDs(sc.Instances[i].Prefab)
			if !ok {
				continue
			}
			for _, e := range inPrefab {
				refs[SubID(r.old, e)] = SubID(r.new, e)
			}
		}
	}
	replace := func(id uuid.UUID) (uuid.UUID, bool) { n, ok := refs[id]; return n, ok }
	remap := func(es []SceneEntity) error {
		for _, e := range es {
			for _, c := range e.Components {
				for i, field := range c.Fields {
					v, err := RemapUUIDs(field.Value, replace)
					if err != nil {
						return err
					}
					c.Fields[i].Value = v
				}
			}
		}
		return nil
	}
	if err := remap(sc.Entities); err != nil {
		return nil, err
	}
	for i := range sc.Instances {
		in := &sc.Instances[i]
		if n, ok := refs[in.Parent]; ok {
			in.Parent = n
		}
		if err := remap(in.Added); err != nil {
			return nil, err
		}
		for j := range in.Overrides {
			o := &in.Overrides[j]
			if o.Raw == nil {
				v, err := RemapUUIDs(o.Value, replace)
				if err != nil {
					return nil, err
				}
				o.Value = v
			}
		}
	}
	sc.Sort()
	*scene = sc
	return ids, nil
}
