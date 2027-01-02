package world

import (
	"maps"
	"slices"
	"uuid"
)

// EntityTargets returns the entities a scene's fields refer to through
// entity references (fields whose schema says Reference "entity", scalar
// or array), sorted: in its entities, its prefab instances' added
// entities and its overrides. The nil UUID is left out. Components and
// overrides of unknown types are opaque and not read.
func EntityTargets(sc *Scene, types *Types) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	fields := func(es []SceneEntity) {
		for i := range es {
			for j := range es[i].Components {
				c := &es[i].Components[j]
				ct, ok := types.ByName(c.Name)
				if !c.Known() || !ok {
					continue
				}
				s := ct.Schema()
				for _, f := range c.Fields {
					if fs, ok := s.Field(f.ID); ok && fs.Reference == "entity" {
						for id := range uuids(f.Value) {
							seen[id] = true
						}
					}
				}
			}
		}
	}
	fields(sc.Entities)
	for i := range sc.Instances {
		in := &sc.Instances[i]
		fields(in.Added)
		for _, o := range in.Overrides {
			ct, ok := types.ByName(o.Component)
			if o.Raw != nil || !ok {
				continue
			}
			s := ct.Schema()
			if fs := fieldByName(s, o.Field); fs != nil && fs.Reference == "entity" {
				for id := range uuids(o.Value) {
					seen[id] = true
				}
			}
		}
	}
	delete(seen, uuid.UUID{})
	return slices.SortedFunc(maps.Keys(seen), uuid.UUID.Compare)
}

// QualifyLinks sets sc.Links to the links its references need: for every
// entity target that is not an entity or instance of sc itself, the scene
// resolve names. A target resolve does not know stays bare, read as an
// entity of the same scene or one the reference index resolves. The parts of
// a prefab instance are in no list of sc, so resolve must not answer with the
// scene of sc.
func QualifyLinks(sc *Scene, types *Types, resolve func(uuid.UUID) (uuid.UUID, bool)) {
	own := make(map[uuid.UUID]bool, len(sc.Entities)+len(sc.Instances))
	for i := range sc.Entities {
		own[sc.Entities[i].ID] = true
	}
	for i := range sc.Instances {
		own[sc.Instances[i].ID] = true
		for j := range sc.Instances[i].Added {
			own[sc.Instances[i].Added[j].ID] = true
		}
	}
	sc.Links = nil
	for _, id := range EntityTargets(sc, types) {
		if own[id] {
			continue
		}
		if scene, ok := resolve(id); ok && scene != (uuid.UUID{}) {
			if sc.Links == nil {
				sc.Links = map[uuid.UUID]uuid.UUID{}
			}
			sc.Links[id] = scene
		}
	}
}

// RelinkScene rewrites the links table of the file of scene: it parses data
// (migrating it in memory), qualifies its references with resolve as
// [QualifyLinks] does, and writes it canonically. A target in scene itself
// gets no link, also one that comes from a prefab instance, which only
// resolve can tell. Everything else in the
// file is kept. It is how a move rewrites the links of a scene that is not
// loaded (blueprint §9, "Moving an entity to another sub-scene").
func RelinkScene(data []byte, scene uuid.UUID, types *Types, resolve func(uuid.UUID) (uuid.UUID, bool)) ([]byte, error) {
	sc, err := ParseScene(data, types, nil)
	if err != nil {
		return nil, err
	}
	QualifyLinks(sc, types, func(id uuid.UUID) (uuid.UUID, bool) {
		s, ok := resolve(id)
		return s, ok && s != scene
	})
	return MarshalScene(sc, types)
}

// Resolve returns where an entity a scene refers to lives: the scene the
// index holds it in, else the scene's own link for it. The second result
// is false for an entity neither knows.
func (x *RefIndex) Resolve(scene, id uuid.UUID) (EntityRef, bool) {
	if owner, ok := x.Scene(id); ok {
		return EntityRef{owner, id}, true
	}
	if si := x.scenes[scene]; si != nil {
		if s, ok := si.links[id]; ok {
			return EntityRef{s, id}, true
		}
	}
	return EntityRef{}, false
}

// Links returns the links table a scene should hold now: every entity it
// refers to that another indexed scene holds, with that scene, and every
// target no indexed scene holds with the scene's existing link, if any.
func (x *RefIndex) Links(scene uuid.UUID) map[uuid.UUID]uuid.UUID {
	si := x.scenes[scene]
	if si == nil {
		return nil
	}
	x.rebuild()
	var out map[uuid.UUID]uuid.UUID
	for _, id := range si.targets {
		owner, held := x.owner[id]
		if held && owner == scene {
			continue
		}
		if !held {
			if owner, held = si.links[id]; !held {
				continue
			}
		}
		if out == nil {
			out = map[uuid.UUID]uuid.UUID{}
		}
		out[id] = owner
	}
	return out
}

// StaleLinks returns, sorted, the indexed scenes whose stored links
// differ from [RefIndex.Links]: after a move, the scenes to rewrite with
// [RelinkScene] (or, if loaded, to re-save).
func (x *RefIndex) StaleLinks() []uuid.UUID {
	var out []uuid.UUID
	for _, scene := range slices.SortedFunc(maps.Keys(x.scenes), uuid.UUID.Compare) {
		want := x.Links(scene)
		if len(want) != len(x.scenes[scene].links) || !maps.Equal(want, x.scenes[scene].links) {
			out = append(out, scene)
		}
	}
	return out
}
