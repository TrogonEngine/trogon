package world

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Instance is a prefab instance in a scene: the prefab's GUID and what
// this instance changes, never a copy of the prefab (blueprint §7: sparse
// overrides). Entities inside it get their IDs from the instance's ID and
// their ID in the prefab ([SubID]), so several and nested instances of one
// prefab never collide (§15.7).
//
// A prefab is a [Scene] like any other. A variant is a prefab whose scene
// holds an instance of its base with overrides; expansion applies base,
// then variant, then instance, in that fixed order.
type Instance struct {
	ID     uuid.UUID // the instance's own stable ID in its scene
	Prefab uuid.UUID // the prefab asset's GUID
	// Parent, if not nil, becomes the parent of the prefab's root entities.
	Parent    uuid.UUID
	Overrides []Override
	// Removed lists prefab entities (by their ID in the prefab) this
	// instance leaves out.
	Removed []uuid.UUID
	// Added holds entities this instance adds. Their own IDs are scene
	// IDs; a world.parent that names an entity of the prefab uses the
	// entity's ID in the prefab.
	Added []SceneEntity
}

// Override sets one field of one prefab entity in an instance.
type Override struct {
	Entity    uuid.UUID // the entity's ID in the prefab
	Component string    // stable component name
	Field     string    // stable field name
	// Value is the field's value when the component and field are known.
	Value core.Value
	// Raw keeps the value of an override whose component or field this
	// build does not know, so it is written back unchanged.
	Raw jsontext.Value
}

func (in *Instance) sort() {
	slices.SortFunc(in.Overrides, func(a, b Override) int {
		return cmp.Or(a.Entity.Compare(b.Entity), strings.Compare(a.Component, b.Component), strings.Compare(a.Field, b.Field))
	})
	slices.SortFunc(in.Removed, uuid.UUID.Compare)
	in.Removed = slices.Compact(in.Removed)
	sub := Scene{Entities: in.Added}
	sub.Sort()
}

// PrefabSource returns the scene of the prefab with the given GUID. The
// assets plugin serves prefabs; tests use a map.
type PrefabSource func(guid uuid.UUID) (*Scene, bool)

// Diagnostic reports something expansion kept or repaired instead of
// failing (blueprint §15.7); world.diagnostics lists them.
type Diagnostic struct {
	// Kind is "orphan_override" (its entity, component or field is not in
	// the prefab, or it is a parent that would close a loop with the links
	// of the prefab: kept in the instance, not applied), "orphan_removal"
	// (removes an entity the prefab no longer has) or "rehomed" (an
	// entity whose parent left the prefab now hangs from the instance
	// root). An entity is re-homed when its parent left the prefab: the
	// base removed it, the instance removed it, or the base reparented the
	// entity under one the instance removed. Its overrides still apply,
	// since they name the entity, not its place. When the instance root is
	// gone too, or is the entity itself or below it, the entity hangs from
	// the instance's parent.
	Kind     string
	Instance uuid.UUID
	Entity   uuid.UUID
	Detail   string
}

// PrefabDiagnostics is a world's resource *PrefabDiagnostics: the
// diagnostics of the prefab expansion of the scene the world was last
// built from (blueprint §15.7: orphaned overrides are kept and re-homed
// children listed, in world.diagnostics). The world plugin sets it each
// time it builds a world from a baked scene; a world built otherwise has
// none.
type PrefabDiagnostics struct {
	// Scene is the GUID of the scene asset the world was built from.
	Scene uuid.UUID
	// List holds the diagnostics in the order expansion made them.
	List []Diagnostic
}

// PrefabDiagnosticsOf returns the prefab diagnostics of the scene w was
// last built from, and false for a world not built from a scene.
func PrefabDiagnosticsOf(w *core.World) (*PrefabDiagnostics, bool) {
	d, ok := w.Resource[*PrefabDiagnostics]()
	return d, ok && d != nil
}

// MaxPrefabDepth is the deepest prefab nesting [Expand] follows.
const MaxPrefabDepth = 16

// Expand returns sc with every prefab instance replaced by its entities,
// recursively, plus a diagnostic for each orphan kept or child re-homed.
// A missing prefab, a prefab that contains itself at any depth, nesting
// deeper than [MaxPrefabDepth], or two entities that end with one ID fail.
// sc is not changed.
func Expand(sc *Scene, src PrefabSource, types *Types) (*Scene, []Diagnostic, error) {
	return expand(sc, src, types, false)
}

// ExpandForPreview is [Expand] for command planners that emit UUID arrays
// themselves. Only UUID arrays of top-level instances stay in prefab space.
// The caller must map IDs of surviving prefab entities through [SubID]
// before use. This avoids retaining a new array for every preview ID.
func ExpandForPreview(sc *Scene, src PrefabSource, types *Types) (*Scene, []Diagnostic, error) {
	return expand(sc, src, types, true)
}

func expand(sc *Scene, src PrefabSource, types *Types, preview bool) (*Scene, []Diagnostic, error) {
	x := expander{src: src, types: types, preview: preview}
	out, err := x.scene(sc, nil)
	if err != nil {
		return nil, nil, err
	}
	out.Sort()
	if err := out.check(); err != nil {
		return nil, nil, err
	}
	return out, x.diags, nil
}

type expander struct {
	src     PrefabSource
	types   *Types
	diags   []Diagnostic
	preview bool
}

// scene flattens sc. path holds the GUIDs of the prefabs being expanded,
// outermost first.
func (x *expander) scene(sc *Scene, path []uuid.UUID) (*Scene, error) {
	out := &Scene{Entities: cloneEntities(sc.Entities)}
	if len(path) == 0 {
		out.Links = maps.Clone(sc.Links) // a prefab's own links do not qualify the scene
	}
	for i := range sc.Instances {
		es, err := x.instance(&sc.Instances[i], path)
		if err != nil {
			return nil, err
		}
		out.Entities = append(out.Entities, es...)
	}
	return out, nil
}

func (x *expander) instance(in *Instance, path []uuid.UUID) ([]SceneEntity, error) {
	if i := slices.Index(path, in.Prefab); i >= 0 {
		return nil, fmt.Errorf("%w: prefab cycle %s: prefab %s contains itself (instance %s)", ErrScene, chain(path[i:], in.Prefab), in.Prefab, in.ID)
	}
	if len(path) >= MaxPrefabDepth {
		return nil, fmt.Errorf("%w: prefab nesting deeper than MaxPrefabDepth (%d) at instance %s of prefab %s: %s", ErrScene, MaxPrefabDepth, in.ID, in.Prefab, chain(path, in.Prefab))
	}
	p, ok := x.src(in.Prefab)
	if !ok {
		return nil, fmt.Errorf("%w: instance %s: prefab %s not found", ErrScene, in.ID, in.Prefab)
	}
	// Base first: the prefab's own instances (a variant's base) expand
	// with the prefab, in prefab space.
	flat, err := x.scene(p, append(path, in.Prefab))
	if err != nil {
		return nil, err
	}
	es := flat.Entities
	slices.SortFunc(es, func(a, b SceneEntity) int { return a.ID.Compare(b.ID) })
	// ids is the prefab's entities by ID, before removals.
	ids := make([]uuid.UUID, len(es))
	for i := range es {
		ids[i] = es[i].ID
	}
	find := func(id uuid.UUID) int {
		i, ok := slices.BinarySearchFunc(es, id, func(e SceneEntity, id uuid.UUID) int { return e.ID.Compare(id) })
		if !ok {
			return -1
		}
		return i
	}
	// The instance root: the first root of the prefab, by ID.
	root := uuid.UUID{}
	for i := range es {
		if parentOf(&es[i]) == (uuid.UUID{}) {
			root = es[i].ID
			break
		}
	}
	// Removals.
	removed := map[uuid.UUID]bool{}
	for _, id := range in.Removed {
		if find(id) < 0 {
			x.diags = append(x.diags, Diagnostic{Kind: "orphan_removal", Instance: in.ID, Entity: id, Detail: "the prefab has no such entity"})
			continue
		}
		removed[id] = true
	}
	if len(removed) > 0 {
		es = slices.DeleteFunc(es, func(e SceneEntity) bool { return removed[e.ID] })
		if removed[root] {
			root = uuid.UUID{}
		}
	}
	// Overrides, onto prefab-space entities. base holds the prefab's own
	// parent of each entity whose parent is overridden.
	base := map[uuid.UUID]uuid.UUID{}
	for _, o := range in.Overrides {
		i := find(o.Entity)
		if i < 0 || o.Raw != nil {
			x.orphan(in, o, "entity, component or field not in the prefab")
			continue
		}
		ct, ok := x.types.ByName(o.Component)
		var fs *core.FieldSchema
		if ok {
			fs = fieldByName(ct.Schema(), o.Field)
		}
		c := componentOf(&es[i], o.Component)
		if !ok || fs == nil || c == nil {
			x.orphan(in, o, "entity, component or field not in the prefab")
			continue
		}
		if _, ok := base[o.Entity]; o.Component == parentName && !ok {
			base[o.Entity] = parentOf(&es[i])
		}
		setSceneField(c, fs.ID, o.Value)
	}
	// Added entities join in prefab space.
	es = append(es, cloneEntities(in.Added)...)
	below := func(id, top uuid.UUID) bool { return id == top }
	if len(base) > 0 {
		below = x.openLoops(in, es, base)
	}
	inSet := func(id uuid.UUID) bool {
		_, ok := slices.BinarySearchFunc(ids, id, uuid.UUID.Compare)
		return ok && !removed[id]
	}
	added := map[uuid.UUID]bool{}
	for _, a := range in.Added {
		added[a.ID] = true
	}
	// Re-home entities whose parent left the prefab, then remap prefab
	// space to scene space.
	for i := range es {
		e := &es[i]
		par := parentOf(e)
		externalParent := false
		if par != (uuid.UUID{}) && !inSet(par) && !added[par] {
			x.diags = append(x.diags, Diagnostic{Kind: "rehomed", Instance: in.ID, Entity: e.ID, Detail: "parent " + par.String() + " is not in the prefab"})
			to := root
			if to == (uuid.UUID{}) && added[e.ID] || below(to, e.ID) {
				// The instance root is gone too, or hangs from this
				// entity: it hangs from the instance's parent, as the
				// prefab's roots do.
				to, externalParent = uuid.UUID{}, true
			}
			setParent(e, to)
			par = to
		}
		if !added[e.ID] && par == (uuid.UUID{}) && in.Parent != (uuid.UUID{}) {
			externalParent = true
		}
		if !added[e.ID] {
			e.ID = SubID(in.ID, e.ID)
		}
		for j := range e.Components {
			c := &e.Components[j]
			for k := range c.Fields {
				if x.preview && len(path) == 0 && c.Fields[k].Value.Kind() == core.KindArray {
					continue
				}
				v, err := RemapUUIDs(c.Fields[k].Value, func(id uuid.UUID) (uuid.UUID, bool) {
					if inSet(id) {
						return SubID(in.ID, id), true
					}
					return id, false
				})
				if err != nil {
					return nil, err
				}
				c.Fields[k].Value = v
			}
		}
		// The instance parent is already in scene space. It can share a
		// UUID with a prefab entity and must never pass through RemapUUIDs.
		if externalParent {
			setParent(e, in.Parent)
		}
	}
	return es, nil
}

// openLoops takes back the overridden parents that close a loop in es, the
// entities of in: the prefab may have changed since they were set. The members
// of a loop count as roots, so they would leave the instance without a word.
// It returns a function that reports whether id is top or somewhere below it.
func (x *expander) openLoops(in *Instance, es []SceneEntity, base map[uuid.UUID]uuid.UUID) func(id, top uuid.UUID) bool {
	parents := make(map[uuid.UUID]uuid.UUID, len(es))
	for i := range es {
		parents[es[i].ID] = parentOf(&es[i])
	}
	below := func(id, top uuid.UUID) bool {
		for range len(parents) + 1 { // the prefab itself may hold a loop
			if id == top {
				return true
			}
			var ok bool
			if id, ok = parents[id]; !ok {
				break
			}
		}
		return false
	}
	// Taking one back can close a loop with another one.
	for again := true; again; {
		again = false
		for _, o := range in.Overrides {
			own, ok := base[o.Entity]
			if !ok || o.Component != parentName || !below(parents[o.Entity], o.Entity) {
				continue
			}
			i := slices.IndexFunc(es, func(e SceneEntity) bool { return e.ID == o.Entity })
			setSceneField(componentOf(&es[i], parentName), 1, core.UUIDValue(own))
			parents[o.Entity] = own
			delete(base, o.Entity)
			x.orphan(in, o, "the parent is the entity itself or below it")
			again = true
		}
	}
	return below
}

// chain writes a path of prefab GUIDs and the next one as "a -> b -> c".
func chain(path []uuid.UUID, next uuid.UUID) string {
	var b strings.Builder
	for _, g := range path {
		b.WriteString(g.String())
		b.WriteString(" -> ")
	}
	b.WriteString(next.String())
	return b.String()
}

func (x *expander) orphan(in *Instance, o Override, why string) {
	x.diags = append(x.diags, Diagnostic{Kind: "orphan_override", Instance: in.ID, Entity: o.Entity, Detail: o.Component + "." + o.Field + ": " + why})
}

func cloneEntities(es []SceneEntity) []SceneEntity {
	out := make([]SceneEntity, len(es))
	for i, e := range es {
		out[i] = SceneEntity{ID: e.ID, Components: make([]SceneComponent, len(e.Components))}
		for j, c := range e.Components {
			out[i].Components[j] = SceneComponent{Name: c.Name, Fields: slices.Clone(c.Fields), Raw: c.Raw}
		}
	}
	return out
}

func componentOf(e *SceneEntity, name string) *SceneComponent {
	for i := range e.Components {
		if e.Components[i].Name == name && e.Components[i].Known() {
			return &e.Components[i]
		}
	}
	return nil
}

func setSceneField(c *SceneComponent, id core.FieldID, v core.Value) {
	for i := range c.Fields {
		if c.Fields[i].ID == id {
			c.Fields[i].Value = v
			return
		}
	}
	c.Fields = append(c.Fields, SceneField{ID: id, Value: v})
	slices.SortFunc(c.Fields, func(a, b SceneField) int { return cmp.Compare(a.ID, b.ID) })
}

// parentOf returns the world.parent of a scene entity, or the nil UUID.
func parentOf(e *SceneEntity) uuid.UUID {
	c := componentOf(e, parentName)
	if c == nil {
		return uuid.UUID{}
	}
	for _, f := range c.Fields {
		if f.ID == 1 && f.Value.Kind() == core.KindUUID {
			return f.Value.UUID()
		}
	}
	return uuid.UUID{}
}

// setParent sets (or, with the nil UUID, clears) a scene entity's parent.
func setParent(e *SceneEntity, p uuid.UUID) {
	c := componentOf(e, parentName)
	if p == (uuid.UUID{}) {
		if c != nil {
			e.Components = slices.DeleteFunc(e.Components, func(x SceneComponent) bool { return x.Name == parentName })
		}
		return
	}
	if c == nil {
		e.Components = append(e.Components, SceneComponent{Name: parentName, Fields: []SceneField{}})
		c = &e.Components[len(e.Components)-1]
	}
	setSceneField(c, 1, core.UUIDValue(p))
}

const parentName = "world.parent"

func decodeInstance(types *Types, di *DocInstance) (Instance, error) {
	var in Instance
	var err error
	if in.ID, err = parseUUID(di.ID); err != nil {
		return in, fmt.Errorf("%w: instance id %q: %w", ErrScene, di.ID, err)
	}
	if in.Prefab, err = parseUUID(di.Prefab); err != nil {
		return in, fmt.Errorf("%w: instance %s prefab %q: %w", ErrScene, in.ID, di.Prefab, err)
	}
	if di.Parent != "" {
		if in.Parent, err = parseUUID(di.Parent); err != nil {
			return in, fmt.Errorf("%w: instance %s parent %q: %w", ErrScene, in.ID, di.Parent, err)
		}
	}
	for _, r := range di.Removed {
		id, err := parseUUID(r)
		if err != nil {
			return in, fmt.Errorf("%w: instance %s removed %q: %w", ErrScene, in.ID, r, err)
		}
		in.Removed = append(in.Removed, id)
	}
	for _, do := range di.Overrides {
		o := Override{Component: do.Component, Field: do.Field}
		if o.Entity, err = parseUUID(do.Entity); err != nil {
			return in, fmt.Errorf("%w: instance %s override entity %q: %w", ErrScene, in.ID, do.Entity, err)
		}
		var fs *core.FieldSchema
		if ct, ok := types.ByName(do.Component); ok {
			fs = fieldByName(ct.Schema(), do.Field)
		}
		if fs == nil {
			raw := do.Value.Clone()
			if err := raw.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
				return in, fmt.Errorf("%w: instance %s override: %w", ErrScene, in.ID, err)
			}
			o.Raw = raw
		} else if o.Value, err = ParseJSONValue(fs, do.Value); err != nil {
			return in, fmt.Errorf("%w: instance %s override %s.%s: %w", ErrScene, in.ID, do.Component, do.Field, err)
		}
		in.Overrides = append(in.Overrides, o)
	}
	added, err := decodeDocument(&Document{SchemaVersion: SceneVersion, Entities: di.Added}, types)
	if err != nil {
		return in, fmt.Errorf("%w: instance %s added: %w", ErrScene, in.ID, err)
	}
	in.Added = added.Entities
	return in, nil
}
