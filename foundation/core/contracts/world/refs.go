package world

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// OnRefs says what deleting an entity or an asset does to the references
// to it (blueprint §15.7, "Deleting a referenced entity or asset"). The
// zero value is RefsFail.
type OnRefs uint8

// The reference policies of a delete.
const (
	// RefsFail refuses the delete while anything outside it refers to
	// what it deletes. It is the default: nothing dangles by surprise.
	RefsFail OnRefs = iota
	// RefsNull sets every reference into the delete to the nil UUID,
	// which reads as "none" (blueprint §7).
	RefsNull
	// RefsCascade deletes every entity that refers into the delete as
	// well (with its subtree), and so on, until nothing outside refers
	// in.
	RefsCascade
)

// String returns the policy as written in agent calls: "fail", "null" or
// "cascade".
func (o OnRefs) String() string {
	switch o {
	case RefsFail:
		return "fail"
	case RefsNull:
		return "null"
	case RefsCascade:
		return "cascade"
	}
	return fmt.Sprintf("OnRefs(%d)", uint8(o))
}

// ParseOnRefs parses "fail", "null" or "cascade"; "" is "fail".
func ParseOnRefs(s string) (OnRefs, error) {
	switch s {
	case "", "fail":
		return RefsFail, nil
	case "null":
		return RefsNull, nil
	case "cascade":
		return RefsCascade, nil
	}
	return 0, core.Codef(core.CodeInvalid, "on_refs %q: use fail, null or cascade", s)
}

// EntityRef names an entity across scenes: the GUID of the scene that
// holds it and its stable ID (blueprint §7, §15.7; conventions K5).
type EntityRef struct {
	Scene uuid.UUID
	ID    uuid.UUID
}

func (r EntityRef) compare(o EntityRef) int {
	return cmp.Or(r.Scene.Compare(o.Scene), r.ID.Compare(o.ID))
}

// Reference is one field that holds the stable ID of an entity or the
// GUID of an asset: From's component Component, field Field (stable
// names), holding To.
type Reference struct {
	From      EntityRef
	Component string
	Field     string
	To        uuid.UUID
}

func (r Reference) compare(o Reference) int {
	return cmp.Or(r.From.compare(o.From), strings.Compare(r.Component, o.Component), strings.Compare(r.Field, o.Field), r.To.Compare(o.To))
}

func (r Reference) String() string {
	return fmt.Sprintf("%s.%s of entity %s in scene %s", r.Component, r.Field, r.From.ID, r.From.Scene)
}

// RefIndex is the reference index of a project: for every scene, loaded
// or not, the entities it holds, their parent links and every reference
// field, so a delete can find what refers to an entity or an asset
// anywhere (blueprint §15.7: "The reference index covers unloaded
// scenes").
//
// A scene that is not loaded is indexed from its file ([RefIndex.IndexFile]);
// a loaded one from its world ([Capture] with core.ScenePersist, then
// [RefIndex.SetScene]). Whoever loads, saves or edits a scene re-indexes
// it, so the index of an unloaded scene is the one of its file on disk.
//
// A reference is any authored or editor field of kind UUID in a known
// component, holding a non-nil value, except world.parent, which is the
// hierarchy (a delete takes the subtree). Entity IDs and asset GUIDs are
// both UUIDs, so one index serves both: an ID the index holds as an
// entity is an entity, any other is taken as an asset. Components of
// unknown types are opaque and not indexed. Entity IDs are taken to be
// unique across the project (scenefmt checks them per scene).
//
// A RefIndex is not synchronized.
type RefIndex struct {
	scenes map[uuid.UUID]*sceneIndex

	// Rebuilt from scenes when dirty.
	dirty    bool
	owner    map[uuid.UUID]uuid.UUID   // entity -> its scene
	to       map[uuid.UUID][]Reference // target -> references to it
	children map[uuid.UUID][]uuid.UUID // parent -> children
}

type sceneIndex struct {
	parents map[uuid.UUID]uuid.UUID // every entity of the scene -> its parent link (nil for none)
	refs    []Reference
	links   map[uuid.UUID]uuid.UUID // the scene's links table, as stored
	targets []uuid.UUID             // entities its entity references name, sorted
}

// NewRefIndex returns an empty index.
func NewRefIndex() *RefIndex { return &RefIndex{scenes: map[uuid.UUID]*sceneIndex{}} }

// SetScene indexes sc as scene, replacing what the index held for it. sc
// must be expanded ([Expand]): its entities are the ones in the world,
// with the IDs references use.
func (x *RefIndex) SetScene(scene uuid.UUID, sc *Scene, types *Types) {
	si := &sceneIndex{parents: make(map[uuid.UUID]uuid.UUID, len(sc.Entities)), links: maps.Clone(sc.Links), targets: EntityTargets(sc, types)}
	for i := range sc.Entities {
		e := &sc.Entities[i]
		si.parents[e.ID] = parentOf(e)
		for j := range e.Components {
			c := &e.Components[j]
			ct, ok := types.ByName(c.Name)
			if !c.Known() || !ok || c.Name == parentName {
				continue
			}
			for _, f := range c.Fields {
				if fs, ok := ct.Schema().Field(f.ID); ok {
					for id := range uuids(f.Value) {
						if id != (uuid.UUID{}) {
							si.refs = append(si.refs, Reference{From: EntityRef{scene, e.ID}, Component: c.Name, Field: fs.Name, To: id})
						}
					}
				}
			}
		}
	}
	slices.SortFunc(si.refs, Reference.compare)
	si.refs = slices.Compact(si.refs) // one dependency per field and target
	x.scenes[scene] = si
	x.dirty = true
}

// IndexFile indexes a scene file that is not loaded: it parses data
// (migrating it in memory), expands its prefab instances and indexes the
// result as scene.
func (x *RefIndex) IndexFile(scene uuid.UUID, data []byte, types *Types, migs *Migrations, src PrefabSource) error {
	sc, err := ParseScene(data, types, migs)
	if err != nil {
		return err
	}
	flat, _, err := Expand(sc, src, types)
	if err != nil {
		return err
	}
	x.SetScene(scene, flat, types)
	return nil
}

// RemoveScene drops a scene from the index (its file was deleted).
func (x *RefIndex) RemoveScene(scene uuid.UUID) {
	delete(x.scenes, scene)
	x.dirty = true
}

// RefsTo returns every reference to an entity or asset, sorted.
func (x *RefIndex) RefsTo(id uuid.UUID) []Reference {
	x.rebuild()
	return slices.Clone(x.to[id])
}

// Scene returns the scene that holds an entity.
func (x *RefIndex) Scene(id uuid.UUID) (uuid.UUID, bool) {
	x.rebuild()
	s, ok := x.owner[id]
	return s, ok
}

func (x *RefIndex) rebuild() {
	if !x.dirty && x.owner != nil {
		return
	}
	x.dirty = false
	x.owner = map[uuid.UUID]uuid.UUID{}
	x.to = map[uuid.UUID][]Reference{}
	x.children = map[uuid.UUID][]uuid.UUID{}
	for _, scene := range slices.SortedFunc(maps.Keys(x.scenes), uuid.UUID.Compare) {
		si := x.scenes[scene]
		for _, id := range slices.SortedFunc(maps.Keys(si.parents), uuid.UUID.Compare) {
			x.owner[id] = scene
			if p := si.parents[id]; p != (uuid.UUID{}) && p != id {
				x.children[p] = append(x.children[p], id)
			}
		}
		for _, r := range si.refs {
			x.to[r.To] = append(x.to[r.To], r)
		}
	}
	for _, rs := range x.to {
		slices.SortFunc(rs, Reference.compare)
	}
	for _, cs := range x.children {
		slices.SortFunc(cs, uuid.UUID.Compare)
	}
}

// DeletePlan is what deleting some entities or assets does, found by
// [RefIndex.PlanDelete]. Apply it with [ApplyDelete] to a loaded scene's
// store and [ApplyDeleteToScene] to the file of each unloaded scene in
// [DeletePlan.Scenes], then update the index with [RefIndex.Apply].
type DeletePlan struct {
	Policy OnRefs
	// Entities are deleted: the targets, their subtrees, and with
	// RefsCascade every entity that referred into the delete and its
	// subtree. Sorted.
	Entities []EntityRef
	// Assets are the targets the index does not hold as entities: assets
	// (or entities of scenes outside the index). The delete removes no
	// file; the caller deletes the assets once the plan is applied.
	Assets []uuid.UUID
	// Refs are the references into the delete from outside it: why
	// RefsFail refused, what RefsNull sets to none. Empty for
	// RefsCascade, which deletes their holders instead. Sorted.
	Refs []Reference
}

// Scenes returns the scenes the plan changes, sorted.
func (p *DeletePlan) Scenes() []uuid.UUID {
	var out []uuid.UUID
	for _, e := range p.Entities {
		out = append(out, e.Scene)
	}
	if p.Policy == RefsNull {
		for _, r := range p.Refs {
			out = append(out, r.From.Scene)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return slices.Compact(out)
}

// PlanDelete plans deleting the given entities and assets (by stable ID
// or GUID) under policy on: each entity is deleted with its subtree, and
// the references to everything deleted from outside the delete, in any
// indexed scene, loaded or not, are handled as on says. With RefsFail and
// such references it returns the plan, listing them, and an error with
// core.CodeInvalid: choose null or cascade, or remove the references
// first. A nil target fails with core.CodeInvalid. The index is not
// changed.
func (x *RefIndex) PlanDelete(targets []uuid.UUID, on OnRefs) (*DeletePlan, error) {
	if on > RefsCascade {
		return nil, core.Codef(core.CodeInvalid, "unknown on_refs policy %d", on)
	}
	x.rebuild()
	p := &DeletePlan{Policy: on}
	del := map[uuid.UUID]bool{}
	var queue []uuid.UUID
	take := func(id uuid.UUID) {
		if !del[id] {
			del[id] = true
			queue = append(queue, id)
		}
	}
	for _, t := range targets {
		switch {
		case t == (uuid.UUID{}):
			return nil, core.Codef(core.CodeInvalid, "a delete target is the nil UUID")
		case x.isEntity(t):
			take(t)
		case !slices.Contains(p.Assets, t):
			p.Assets = append(p.Assets, t)
			queue = append(queue, t)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, c := range x.children[id] {
			take(c)
		}
		if on == RefsCascade {
			for _, r := range x.to[id] {
				take(r.From.ID)
			}
		}
	}
	for id := range del {
		p.Entities = append(p.Entities, EntityRef{x.owner[id], id})
	}
	slices.SortFunc(p.Entities, EntityRef.compare)
	slices.SortFunc(p.Assets, uuid.UUID.Compare)
	for _, id := range append(entityIDs(p.Entities), p.Assets...) {
		for _, r := range x.to[id] {
			if !del[r.From.ID] {
				p.Refs = append(p.Refs, r)
			}
		}
	}
	slices.SortFunc(p.Refs, Reference.compare)
	if on == RefsFail && len(p.Refs) > 0 {
		return p, core.Codef(core.CodeInvalid, "%d references would dangle, the first being %s, which refers to %s: delete with on_refs null or cascade, or remove them first",
			len(p.Refs), p.Refs[0], p.Refs[0].To)
	}
	return p, nil
}

func (x *RefIndex) isEntity(id uuid.UUID) bool { _, ok := x.owner[id]; return ok }

func entityIDs(es []EntityRef) []uuid.UUID {
	out := make([]uuid.UUID, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}

// Apply updates the index after p was applied everywhere: the deleted
// entities, their parent links and their references leave it, and with
// RefsNull the nulled references do too.
func (x *RefIndex) Apply(p *DeletePlan) {
	gone := map[EntityRef]bool{}
	for _, e := range p.Entities {
		gone[e] = true
		if si := x.scenes[e.Scene]; si != nil {
			delete(si.parents, e.ID)
		}
	}
	nulled := map[Reference]bool{}
	if p.Policy == RefsNull {
		for _, r := range p.Refs {
			nulled[r] = true
		}
	}
	for _, si := range x.scenes {
		si.refs = slices.DeleteFunc(si.refs, func(r Reference) bool { return gone[r.From] || nulled[r] })
		// An entity target stays only while a remaining field names it.
		named := map[uuid.UUID]bool{}
		for _, r := range si.refs {
			named[r.To] = true
		}
		for _, p := range si.parents {
			named[p] = true
		}
		si.targets = slices.DeleteFunc(si.targets, func(id uuid.UUID) bool { return !named[id] })
	}
	x.dirty = true
}

// A plan is sorted by source field, then target. Replace all affected
// elements of a field in one pass, even when it names several deletions.
type fieldNull struct {
	Reference
	refs []Reference
}

func (p *DeletePlan) fieldNulls(scene uuid.UUID) []fieldNull {
	if p.Policy != RefsNull {
		return nil
	}
	var out []fieldNull
	for i, r := range p.Refs {
		if r.From.Scene != scene {
			continue
		}
		if len(out) > 0 {
			last := &out[len(out)-1]
			if last.From == r.From && last.Component == r.Component && last.Field == r.Field {
				last.refs = p.Refs[i-len(last.refs) : i+1]
				continue
			}
		}
		out = append(out, fieldNull{r, p.Refs[i : i+1]})
	}
	return out
}

// In an unexpanded instance a reference to a sibling can still be
// expressed in prefab space. Preserve every unaffected element as written.
func (r fieldNull) clear(v core.Value, instance uuid.UUID) (core.Value, error) {
	targets := make(map[uuid.UUID]bool, len(r.refs))
	for _, ref := range r.refs {
		targets[ref.To] = false
	}
	next, err := RemapUUIDs(v, func(id uuid.UUID) (uuid.UUID, bool) {
		if _, ok := targets[id]; !ok && instance != (uuid.UUID{}) && id != (uuid.UUID{}) {
			id = SubID(instance, id)
		}
		if _, ok := targets[id]; ok {
			targets[id] = true
			return uuid.UUID{}, true
		}
		return id, false
	})
	if err != nil {
		return v, err
	}
	for _, ref := range r.refs {
		if !targets[ref.To] {
			return v, core.Codef(core.CodeConflict, "%s no longer holds %s: the reference index is stale", ref, ref.To)
		}
	}
	return next, nil
}

// ApplyDelete applies the part of p that falls in scene to s, the store
// that holds that scene loaded: with RefsNull it sets the references held
// by its entities to the nil UUID, then it destroys its deleted entities.
// It checks everything first and fails with core.CodeConflict, changing
// nothing, when the store does not match the plan (an entity or field is
// gone, or a reference holds another value): the index was stale, so
// re-index the scene and plan again. Like [Store.Destroy] it is a
// structural change: never call it during [Store.Each]. It writes the
// store directly; an edit world's undo history is the caller's (agentapi
// records one).
func ApplyDelete(s Store, scene uuid.UUID, p *DeletePlan) error {
	types := s.Types()
	type nullOp struct {
		at any
		ct *ComponentType
		f  core.FieldID
		v  core.Value
	}
	var nulls []nullOp
	for _, r := range p.fieldNulls(scene) {
		e, ok := s.Lookup(r.From.ID)
		ct, okT := types.ByName(r.Component)
		if !ok || !okT {
			return core.Codef(core.CodeConflict, "%s is not in the store: the reference index is stale", r)
		}
		fs := fieldByName(ct.Schema(), r.Field)
		at := s.Get(e, ct.ID())
		if fs == nil || at == nil {
			return core.Codef(core.CodeConflict, "%s is not in the store: the reference index is stale", r)
		}
		v, _ := ct.GetField(at, fs.ID)
		next, err := r.clear(v, uuid.UUID{})
		if err != nil {
			return err
		}
		nulls = append(nulls, nullOp{at, ct, fs.ID, next})
	}
	var dels []Entity
	for _, er := range p.Entities {
		if er.Scene != scene {
			continue
		}
		e, ok := s.Lookup(er.ID)
		if !ok {
			return core.Codef(core.CodeConflict, "entity %s of scene %s is not in the store: the reference index is stale", er.ID, scene)
		}
		dels = append(dels, e)
	}
	for _, n := range nulls {
		if err := n.ct.SetField(n.at, n.f, n.v); err != nil {
			return err
		}
		s.Touch()
	}
	for _, e := range dels {
		if err := s.Destroy(e); err != nil {
			return err
		}
	}
	if len(dels) > 0 {
		s.HierarchyChanged()
	}
	return nil
}

// ApplyDeleteToScene applies the part of p that falls in scene to sc, the
// scene's file content as parsed (not expanded), for a scene that is not
// loaded. An entity of the scene or one an instance added is removed, and
// its references set to none, directly. An entity that comes from a
// prefab instance is removed by adding it to the instance's Removed list,
// and a reference it holds is set to none by an override, so the prefab
// itself is not changed; src serves the prefabs to find them. An instance
// that loses its last entity goes as a whole: a part that the prefab gains
// later must not appear where it was. It reports
// whether sc changed. An entity or reference the plan names that sc does
// not hold fails with core.CodeConflict (the index was stale), and sc may
// then be partly changed: apply to a copy, or reparse.
func ApplyDeleteToScene(sc *Scene, scene uuid.UUID, p *DeletePlan, src PrefabSource, types *Types) (bool, error) {
	del := map[uuid.UUID]bool{}
	for _, e := range p.Entities {
		if e.Scene == scene {
			del[e.ID] = true
		}
	}
	nulls := p.fieldNulls(scene)
	if len(del) == 0 && len(nulls) == 0 {
		return false, nil
	}
	done := map[uuid.UUID]bool{}   // deleted entities found
	nulled := map[Reference]bool{} // references set to none
	direct := func(entities *[]SceneEntity, instance uuid.UUID) error {
		es := *entities
		for i := range es {
			for _, r := range nulls {
				if r.From.ID != es[i].ID {
					continue
				}
				if f := r.field(&es[i], types); f != nil {
					next, err := r.clear(f.Value, instance)
					if err != nil {
						return err
					}
					f.Value = next
					nulled[r.Reference] = true
				}
			}
		}
		*entities = slices.DeleteFunc(es, func(e SceneEntity) bool {
			if del[e.ID] {
				done[e.ID] = true
				return true
			}
			return false
		})
		return nil
	}
	if err := direct(&sc.Entities, uuid.UUID{}); err != nil {
		return true, err
	}
	lost := make([]bool, len(sc.Instances)) // instances with a deleted entity
	for i := range sc.Instances {
		in := &sc.Instances[i]
		before := len(in.Added)
		if err := direct(&in.Added, in.ID); err != nil {
			return true, err
		}
		lost[i] = len(in.Added) < before
	}
	pending := func() bool {
		return len(done) < len(del) || len(nulled) < len(nulls)
	}
	empty := map[uuid.UUID]bool{} // instances without entities
	for i := range sc.Instances {
		in := &sc.Instances[i]
		if !pending() && (!lost[i] || len(in.Added) > 0) {
			continue
		}
		// Entities from the prefab, by their ID in the scene.
		prefab, ok := src(in.Prefab)
		if !ok {
			continue
		}
		flat, _, err := Expand(prefab, src, types)
		if err != nil {
			return true, err
		}
		for _, pe := range flat.Entities {
			id := SubID(in.ID, pe.ID)
			if del[id] && !done[id] {
				in.Removed = append(in.Removed, pe.ID)
				done[id] = true
				lost[i] = true
			}
			for _, r := range nulls {
				if r.From.ID != id || nulled[r.Reference] {
					continue
				}
				var v core.Value
				if f := r.field(&pe, types); f != nil {
					v = f.Value
				}
				for _, o := range in.Overrides {
					if o.Entity == pe.ID && o.Component == r.Component && o.Field == r.Field {
						v = o.Value
						break
					}
				}
				next, err := r.clear(v, in.ID)
				if err != nil {
					return true, err
				}
				setOverride(in, Override{Entity: pe.ID, Component: r.Component, Field: r.Field, Value: next})
				nulled[r.Reference] = true
			}
		}
		if lost[i] && len(in.Added) == 0 && !slices.ContainsFunc(flat.Entities, func(e SceneEntity) bool { return !slices.Contains(in.Removed, e.ID) }) {
			empty[in.ID] = true
		}
	}
	sc.Instances = slices.DeleteFunc(sc.Instances, func(in Instance) bool { return empty[in.ID] })
	sc.Sort()
	for id := range del {
		if !done[id] {
			return true, core.Codef(core.CodeConflict, "entity %s is not in scene %s: the reference index is stale", id, scene)
		}
	}
	for _, r := range nulls {
		if !nulled[r.Reference] {
			return true, core.Codef(core.CodeConflict, "%s is not in the scene: the reference index is stale", r)
		}
	}
	return true, nil
}

func (r fieldNull) field(e *SceneEntity, types *Types) *SceneField {
	c := componentOf(e, r.Component)
	ct, ok := types.ByName(r.Component)
	if c == nil || !ok {
		return nil
	}
	fs := fieldByName(ct.Schema(), r.Field)
	if fs == nil {
		return nil
	}
	for i := range c.Fields {
		if c.Fields[i].ID == fs.ID {
			return &c.Fields[i]
		}
	}
	return nil
}

// setOverride adds o to the instance, replacing an override of the same
// entity, component and field.
func setOverride(in *Instance, o Override) {
	for i := range in.Overrides {
		if x := &in.Overrides[i]; x.Entity == o.Entity && x.Component == o.Component && x.Field == o.Field {
			*x = o
			return
		}
	}
	in.Overrides = append(in.Overrides, o)
}
