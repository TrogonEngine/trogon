package world

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// SceneVersion is the "schema_version" this build writes. A file with a
// higher version is refused (blueprint §15.7: an older binary never writes
// a newer file); a lower one is migrated in memory first (see
// [Migrations]).
const SceneVersion = 1

// SceneCodec binds the reader and canonical writer to the same schema.
// Version and Types describe the target build, never an input file.
// The migration chain must cover every earlier version being read.
type SceneCodec struct {
	Version    int
	Types      *Types
	Migrations *Migrations
}

// CurrentSceneCodec selects the published scene format of this build.
func CurrentSceneCodec(types *Types) SceneCodec {
	return SceneCodec{Version: SceneVersion, Types: types, Migrations: SceneMigrations()}
}

// Scene is the authoring form of a world or a prefab: the content of a
// scene file. Its JSON form is canonical (blueprint §7): entities sorted by
// stable ID, components by stable name, fields in field-ID order, floats
// as their shortest round-trip form with -0 written as 0, two-space
// indentation, a final newline. The same Scene always gives the same
// bytes, so parse, write is byte-identical for a canonical file and diffs
// stay minimal.
type Scene struct {
	Entities  []SceneEntity
	Instances []Instance // prefab instances, see prefab.go
	// Links qualifies the scene's references to entities held by other
	// scenes: each such entity's stable ID maps to the GUID of the scene
	// that holds it. With the field value it forms EntityRef{scene, uuid}
	// (blueprint §7, conventions K5). A reference whose target is not in
	// Links is to an entity of this scene, or to one the reference index
	// resolves. Fields keep bare UUIDs, so merges and undo stay per field,
	// and moving an entity rewrites one entry per referring scene. Written
	// as the top-level "links" object.
	Links map[uuid.UUID]uuid.UUID
}

// SceneEntity is one entity of a scene.
type SceneEntity struct {
	ID         uuid.UUID
	Components []SceneComponent
}

// SceneComponent is one component of a scene entity. A component whose
// type this build does not know (a removed plugin) keeps its JSON in Raw,
// canonicalized, and is written back unchanged: the editor shows it as
// "missing type" (blueprint §15.7).
type SceneComponent struct {
	Name   string
	Fields []SceneField // ascending field ID; nil for an unknown type
	Raw    jsontext.Value
}

// SceneField is one stored field value.
type SceneField struct {
	ID    core.FieldID
	Value core.Value
}

// Known reports whether the component's type was known when the scene was
// read or captured.
func (c *SceneComponent) Known() bool { return c.Raw == nil }

// ErrScene reports a scene file that cannot be read or a scene that cannot
// be written or instantiated.
const ErrScene core.Error = "world: bad scene"

// Capture returns the entities of s as a Scene: each entity with every
// stored component (see [Stored]) and the fields of the classes in m, in
// canonical order. Scene files use core.ScenePersist.
func Capture(s Store, m core.ClassMask) *Scene {
	sc := &Scene{Entities: make([]SceneEntity, 0, s.Len())}
	types := s.Types()
	rd := newComponentReader(s, m)
	for i := range s.Len() {
		e, id := rd.entity(i)
		se := SceneEntity{ID: id}
		for j := rd.next(0); j < types.Len(); j = rd.next(j + 1) {
			ct := types.At(j)
			p := rd.get(e, j, ct)
			if p == nil {
				continue
			}
			sc := SceneComponent{Name: ct.Name(), Fields: []SceneField{}}
			for _, f := range ct.Schema().Fields {
				if !f.Class.Persisted() || !m.Has(f.Class) {
					continue
				}
				v, _ := ct.GetField(p, f.ID)
				sc.Fields = append(sc.Fields, SceneField{ID: f.ID, Value: v})
			}
			se.Components = append(se.Components, sc)
		}
		sc.Entities = append(sc.Entities, se)
	}
	sc.Sort()
	return sc
}

// Instantiate spawns the scene's entities in s, with their known
// components, holding the given fields over the type defaults. Fields of a
// class outside m are refused, and so is an entity that is already in s.
// Unknown components cannot be stored and are skipped; their number is
// returned. Prefab instances must be expanded first ([Expand]). The
// hierarchy is propagated at the end. On error s may hold part of the
// scene: instantiate into a fresh store, or a workspace.
func Instantiate(s Store, sc *Scene, m core.ClassMask) (skipped int, err error) {
	if len(sc.Instances) > 0 {
		return 0, fmt.Errorf("%w: expand the scene's %d prefab instances before instantiating it", ErrScene, len(sc.Instances))
	}
	types := s.Types()
	if err := sc.checkFields(types, s, m); err != nil {
		return 0, err
	}
	reserveEntities(s, len(sc.Entities))
	var columns []*ComponentType
	for i := range sc.Entities {
		se := &sc.Entities[i]
		columns = columns[:0]
		for j := range se.Components {
			c := &se.Components[j]
			var ct *ComponentType
			if c.Known() {
				ct, _ = types.ByName(c.Name)
			}
			columns = append(columns, ct)
		}
		e, err := spawnLoaded(s, se.ID, columns)
		if err != nil {
			return skipped, fmt.Errorf("%w: entity %s: %w", ErrScene, se.ID, err)
		}
		for j := range se.Components {
			c := &se.Components[j]
			ct := columns[j]
			if ct == nil {
				skipped++
				continue
			}
			p := s.Get(e, ct.ID())
			if p == nil {
				if p, err = s.Add(e, ct.ID()); err != nil {
					return skipped, fmt.Errorf("%w: entity %s: %w", ErrScene, se.ID, err)
				}
			}
			for _, f := range c.Fields {
				if err := ct.SetField(p, f.ID, f.Value); err != nil {
					return skipped, fmt.Errorf("%w: entity %s: %w", ErrScene, se.ID, err)
				}
			}
		}
	}
	s.HierarchyChanged()
	s.Propagate()
	return skipped, nil
}

// Sort puts the scene in canonical order: entities by stable ID,
// components by name, fields by ID, instances by ID and their overrides
// and removals in order.
func (sc *Scene) Sort() {
	slices.SortFunc(sc.Entities, func(a, b SceneEntity) int { return a.ID.Compare(b.ID) })
	for i := range sc.Entities {
		cs := sc.Entities[i].Components
		slices.SortFunc(cs, func(a, b SceneComponent) int { return strings.Compare(a.Name, b.Name) })
		for j := range cs {
			slices.SortFunc(cs[j].Fields, func(a, b SceneField) int { return cmp.Compare(a.ID, b.ID) })
		}
	}
	slices.SortFunc(sc.Instances, func(a, b Instance) int { return a.ID.Compare(b.ID) })
	for i := range sc.Instances {
		sc.Instances[i].sort()
	}
}

// check reports duplicate IDs and names, which canonical order cannot
// resolve.
func (sc *Scene) check() error {
	var errs []error
	for i := 1; i < len(sc.Entities); i++ {
		if sc.Entities[i].ID == sc.Entities[i-1].ID {
			errs = append(errs, fmt.Errorf("%w: entity %s appears twice", ErrScene, sc.Entities[i].ID))
		}
	}
	for i := range sc.Entities {
		e := &sc.Entities[i]
		if e.ID == (uuid.UUID{}) {
			errs = append(errs, fmt.Errorf("%w: an entity has the nil ID", ErrScene))
		}
		for j := 1; j < len(e.Components); j++ {
			if e.Components[j].Name == e.Components[j-1].Name {
				errs = append(errs, fmt.Errorf("%w: entity %s has component %q twice", ErrScene, e.ID, e.Components[j].Name))
			}
		}
	}
	for i := 1; i < len(sc.Instances); i++ {
		if sc.Instances[i].ID == sc.Instances[i-1].ID {
			errs = append(errs, fmt.Errorf("%w: instance %s appears twice", ErrScene, sc.Instances[i].ID))
		}
	}
	errs = append(errs, sc.checkLinks()...)
	return errors.Join(errs...)
}

// checkLinks reports links that cannot qualify a reference: a nil entity
// or scene, or an entity this scene holds itself.
func (sc *Scene) checkLinks() []error {
	if len(sc.Links) == 0 {
		return nil
	}
	var errs []error
	own := make(map[uuid.UUID]bool, len(sc.Entities)+len(sc.Instances))
	for i := range sc.Entities {
		own[sc.Entities[i].ID] = true
	}
	for i := range sc.Instances {
		own[sc.Instances[i].ID] = true
	}
	for _, id := range slices.SortedFunc(maps.Keys(sc.Links), uuid.UUID.Compare) {
		switch scene := sc.Links[id]; {
		case id == (uuid.UUID{}) || scene == (uuid.UUID{}):
			errs = append(errs, fmt.Errorf("%w: link %s -> %s names the nil ID", ErrScene, id, scene))
		case own[id]:
			errs = append(errs, fmt.Errorf("%w: link %s names an entity of this scene", ErrScene, id))
		}
	}
	return errs
}

// MarshalScene returns the canonical JSON of sc. Component and field names
// come from types; a known component whose type is missing from types
// fails. sc is put in canonical order first.
func MarshalScene(sc *Scene, types *Types) ([]byte, error) {
	return (SceneCodec{Version: SceneVersion, Types: types}).Marshal(sc)
}

// Marshal validates sc and writes canonical JSON at the codec's version.
func (c SceneCodec) Marshal(sc *Scene) ([]byte, error) {
	if c.Version < 1 || c.Types == nil {
		return nil, fmt.Errorf("%w: invalid scene codec", ErrScene)
	}
	sc.Sort()
	if err := sc.check(); err != nil {
		return nil, err
	}
	if err := sc.checkFields(c.Types, nil, 0); err != nil {
		return nil, err
	}
	w := sceneWriter{types: c.Types}
	w.raw("{\n")
	w.raw(`  "schema_version": ` + strconv.Itoa(c.Version))
	w.raw(",\n  \"entities\": [")
	for i := range sc.Entities {
		if i > 0 {
			w.raw(",")
		}
		w.entity(&sc.Entities[i], "    ")
	}
	if len(sc.Entities) > 0 {
		w.raw("\n  ")
	}
	w.raw("]")
	if len(sc.Instances) > 0 {
		w.raw(",\n  \"instances\": [")
		for i := range sc.Instances {
			if i > 0 {
				w.raw(",")
			}
			w.instance(&sc.Instances[i])
		}
		w.raw("\n  ]")
	}
	if len(sc.Links) > 0 {
		w.raw(",\n  \"links\": {")
		for i, id := range slices.SortedFunc(maps.Keys(sc.Links), uuid.UUID.Compare) {
			if i > 0 {
				w.raw(",")
			}
			w.raw("\n    ")
			w.str(id.String())
			w.raw(": ")
			w.str(sc.Links[id].String())
		}
		w.raw("\n  }")
	}
	w.raw("\n}\n")
	if w.err != nil {
		return nil, w.err
	}
	return w.b, nil
}

type sceneWriter struct {
	b     []byte
	types *Types
	err   error
}

func (w *sceneWriter) raw(s string) { w.b = append(w.b, s...) }

func (w *sceneWriter) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *sceneWriter) str(s string) { w.b = strconv.AppendQuote(w.b, s) }

// entity writes one entity object, its opening brace on a new line at
// indent ind.
func (w *sceneWriter) entity(e *SceneEntity, ind string) {
	w.raw("\n" + ind + "{\n" + ind + "  \"id\": ")
	w.str(e.ID.String())
	w.raw(",\n" + ind + "  \"components\": {")
	for i := range e.Components {
		c := &e.Components[i]
		if i > 0 {
			w.raw(",")
		}
		w.raw("\n" + ind + "    ")
		w.str(c.Name)
		w.raw(": ")
		if !c.Known() {
			w.rawValue(c.Raw, ind+"    ")
			continue
		}
		ct, ok := w.types.ByName(c.Name)
		if !ok {
			w.fail(fmt.Errorf("%w: component %q is not registered", ErrScene, c.Name))
			return
		}
		w.raw("{")
		for j, f := range c.Fields {
			fs, ok := ct.Schema().Field(f.ID)
			if !ok {
				w.fail(fmt.Errorf("%w: component %q has no field %d", ErrScene, c.Name, f.ID))
				return
			}
			if j > 0 {
				w.raw(",")
			}
			w.raw("\n" + ind + "      ")
			w.str(fs.Name)
			w.raw(": ")
			w.value(fs, f.Value)
		}
		if len(c.Fields) > 0 {
			w.raw("\n" + ind + "    ")
		}
		w.raw("}")
	}
	if len(e.Components) > 0 {
		w.raw("\n" + ind + "  ")
	}
	w.raw("}\n" + ind + "}")
}

// instance writes one prefab instance object at indent "    ".
func (w *sceneWriter) instance(in *Instance) {
	const ind = "    "
	w.raw("\n" + ind + "{\n" + ind + "  \"id\": ")
	w.str(in.ID.String())
	w.raw(",\n" + ind + "  \"prefab\": ")
	w.str(in.Prefab.String())
	if in.Parent != (uuid.UUID{}) {
		w.raw(",\n" + ind + "  \"parent\": ")
		w.str(in.Parent.String())
	}
	if len(in.Overrides) > 0 {
		w.raw(",\n" + ind + "  \"overrides\": [")
		for i := range in.Overrides {
			o := &in.Overrides[i]
			if i > 0 {
				w.raw(",")
			}
			w.raw("\n" + ind + "    {\"entity\": ")
			w.str(o.Entity.String())
			w.raw(", \"component\": ")
			w.str(o.Component)
			w.raw(", \"field\": ")
			w.str(o.Field)
			w.raw(", \"value\": ")
			if o.Raw != nil {
				v := o.Raw.Clone()
				if err := v.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
					w.fail(fmt.Errorf("%w: %w", ErrScene, err))
					return
				}
				w.b = append(w.b, v...)
			} else {
				ct, ok := w.types.ByName(o.Component)
				var fs *core.FieldSchema
				if ok {
					fs = fieldByName(ct.Schema(), o.Field)
				}
				if fs == nil {
					w.fail(fmt.Errorf("%w: override %s.%s names no known field and has no raw value", ErrScene, o.Component, o.Field))
					return
				}
				w.value(fs, o.Value)
			}
			w.raw("}")
		}
		w.raw("\n" + ind + "  ]")
	}
	if len(in.Removed) > 0 {
		w.raw(",\n" + ind + "  \"removed\": [")
		for i, id := range in.Removed {
			if i > 0 {
				w.raw(", ")
			}
			w.str(id.String())
		}
		w.raw("]")
	}
	if len(in.Added) > 0 {
		w.raw(",\n" + ind + "  \"added\": [")
		for i := range in.Added {
			if i > 0 {
				w.raw(",")
			}
			w.entity(&in.Added[i], ind+"    ")
		}
		w.raw("\n" + ind + "  ]")
	}
	w.raw("\n" + ind + "}")
}

// rawValue writes an opaque value canonicalized (RFC 8785) and indented
// under prefix.
func (w *sceneWriter) rawValue(v jsontext.Value, prefix string) {
	v = v.Clone()
	if err := v.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
		w.fail(fmt.Errorf("%w: %w", ErrScene, err))
		return
	}
	if err := v.Indent(jsontext.WithIndentPrefix(prefix), jsontext.WithIndent("  ")); err != nil {
		w.fail(fmt.Errorf("%w: %w", ErrScene, err))
		return
	}
	w.b = append(w.b, v...)
}

// value writes a field value of the field's kind.
func (w *sceneWriter) value(fs *core.FieldSchema, v core.Value) {
	if err := fs.ValidateValue(v); err != nil {
		w.fail(fmt.Errorf("%w: %w", ErrScene, err))
		return
	}
	w.b = AppendJSONValue(w.b, v)
}

// AppendJSONValue appends the canonical JSON of a field value: a bool, an
// integer, a number in shortest round-trip form (-0 as 0), an array of 2 to
// 4 numbers for vectors and quaternions (x, y, z, w), a UUID string, or a
// text string (escaped as RFC 8785 does). Field arrays use the same
// encoding recursively for each element.
func AppendJSONValue(b []byte, v core.Value) []byte {
	switch v.Kind() {
	case core.KindArray:
		a := v.Array()
		b = append(b, '[')
		for i := range a.Len() {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = AppendJSONValue(b, a.At(i))
		}
		return append(b, ']')
	case core.KindBool:
		return strconv.AppendBool(b, v.Bool())
	case core.KindInt:
		return strconv.AppendInt(b, v.Int(), 10)
	case core.KindUint:
		return strconv.AppendUint(b, v.Uint(), 10)
	case core.KindFloat32:
		return appendFloat(b, float64(v.Float32()), 32)
	case core.KindFloat64:
		return appendFloat(b, v.Float64(), 64)
	case core.KindVec2:
		x := v.Vec2()
		return appendFloats(b, x[:])
	case core.KindVec3:
		x := v.Vec3()
		return appendFloats(b, x[:])
	case core.KindVec4:
		x := v.Vec4()
		return appendFloats(b, x[:])
	case core.KindQuat:
		x := v.Quat()
		return appendFloats(b, x[:])
	case core.KindUUID:
		b = append(b, '"')
		b, _ = v.UUID().AppendText(b)
		return append(b, '"')
	case core.KindText:
		// Text is valid UTF-8 (core.NewText checks it), so this cannot fail.
		b, _ = jsontext.AppendQuote(b, v.Text().String())
		return b
	}
	return append(b, "null"...)
}

func appendFloats(b []byte, xs []float32) []byte {
	b = append(b, '[')
	for i, x := range xs {
		if i > 0 {
			b = append(b, ", "...)
		}
		b = appendFloat(b, float64(x), 32)
	}
	return append(b, ']')
}

func appendFloat(b []byte, x float64, bitSize int) []byte {
	if x == 0 {
		return append(b, '0') // -0 is written as 0
	}
	return strconv.AppendFloat(b, x, 'g', -1, bitSize)
}

// ParseScene reads a scene file: it checks "schema_version", refuses a
// newer one, runs the migrations from an older one in memory, and decodes
// every value against types. Duplicate keys anywhere are rejected
// (encoding/json/v2's default), and so are unknown top-level members,
// unknown fields of known components, values of the wrong kind or out of
// range, and duplicate entity IDs. Components of unknown types are kept
// opaque. A nil migs means no migrations.
func ParseScene(data []byte, types *Types, migs *Migrations) (*Scene, error) {
	return (SceneCodec{Version: SceneVersion, Types: types, Migrations: migs}).Parse(data)
}

// Parse migrates an earlier document in memory before validating its
// component fields and prefab overrides against the target types.
func (c SceneCodec) Parse(data []byte) (*Scene, error) {
	if c.Version < 1 || c.Types == nil {
		return nil, fmt.Errorf("%w: invalid scene codec", ErrScene)
	}
	var doc Document
	if err := json.Unmarshal(data, &doc, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrScene, err)
	}
	if doc.SchemaVersion > c.Version {
		return nil, fmt.Errorf("%w: schema_version %d is newer than this build's %d", ErrScene, doc.SchemaVersion, c.Version)
	}
	if doc.SchemaVersion < 1 {
		return nil, fmt.Errorf("%w: missing or invalid schema_version", ErrScene)
	}
	if doc.SchemaVersion < c.Version {
		if err := c.Migrations.Migrate(&doc, c.Version); err != nil {
			return nil, err
		}
	}
	return decodeDocument(&doc, c.Types)
}

func decodeDocument(doc *Document, types *Types) (*Scene, error) {
	sc := &Scene{Entities: make([]SceneEntity, 0, len(doc.Entities))}
	var errs []error
	for _, de := range doc.Entities {
		id, err := parseUUID(de.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("%w: entity id %q: %w", ErrScene, de.ID, err))
			continue
		}
		se := SceneEntity{ID: id}
		for _, name := range slices.Sorted(maps.Keys(de.Components)) {
			c, err := decodeComponent(types, name, de.Components[name])
			if err != nil {
				errs = append(errs, fmt.Errorf("%w: entity %s: %w", ErrScene, id, err))
				continue
			}
			se.Components = append(se.Components, c)
		}
		sc.Entities = append(sc.Entities, se)
	}
	for _, di := range doc.Instances {
		inst, err := decodeInstance(types, &di)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		sc.Instances = append(sc.Instances, inst)
	}
	for k, v := range doc.Links {
		id, err := parseUUID(k)
		scene, err2 := parseUUID(v)
		if err != nil || err2 != nil {
			errs = append(errs, fmt.Errorf("%w: link %q -> %q: %w", ErrScene, k, v, errors.Join(err, err2)))
			continue
		}
		if sc.Links == nil {
			sc.Links = map[uuid.UUID]uuid.UUID{}
		}
		sc.Links[id] = scene
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	sc.Sort()
	if err := sc.check(); err != nil {
		return nil, err
	}
	if err := sc.checkFields(types, nil, 0); err != nil {
		return nil, err
	}
	return sc, nil
}

func decodeComponent(types *Types, name string, raw jsontext.Value) (SceneComponent, error) {
	ct, ok := types.ByName(name)
	if !ok {
		v := raw.Clone()
		// Opaque components may store exact uint64 values such as generation seeds.
		if err := v.Canonicalize(jsontext.CanonicalizeRawInts(false)); err != nil {
			return SceneComponent{}, fmt.Errorf("component %q: %w", name, err)
		}
		return SceneComponent{Name: name, Raw: v}, nil
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return SceneComponent{}, fmt.Errorf("component %q: %w", name, err)
	}
	c := SceneComponent{Name: name, Fields: []SceneField{}}
	var errs []error
	for _, fname := range slices.Sorted(maps.Keys(fields)) {
		fraw := fields[fname]
		fs := fieldByName(ct.Schema(), fname)
		if fs == nil {
			errs = append(errs, fmt.Errorf("component %q has no field %q", name, fname))
			continue
		}
		v, err := ParseJSONValue(fs, fraw)
		if err != nil {
			errs = append(errs, fmt.Errorf("component %q field %q: %w", name, fname, err))
			continue
		}
		c.Fields = append(c.Fields, SceneField{ID: fs.ID, Value: v})
	}
	return c, errors.Join(errs...)
}

func fieldByName(s *core.ComponentSchema, name string) *core.FieldSchema {
	for i := range s.Fields {
		if s.Fields[i].Name == name {
			return &s.Fields[i]
		}
	}
	return nil
}

// ParseJSONValue decodes a field value written by [AppendJSONValue] and
// checks it against the field: kind, finiteness, range.
func ParseJSONValue(fs *core.FieldSchema, raw jsontext.Value) (core.Value, error) {
	if fs.Kind == core.KindArray {
		return parseJSONArray(fs, raw)
	}
	text := strings.TrimSpace(string(raw))
	var v core.Value
	switch fs.Kind {
	case core.KindBool:
		switch text {
		case "true":
			v = core.BoolValue(true)
		case "false":
			v = core.BoolValue(false)
		default:
			return v, fmt.Errorf("want true or false, got %s", text)
		}
	case core.KindInt:
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return v, fmt.Errorf("want an integer: %w", err)
		}
		v = core.IntValue(n)
	case core.KindUint:
		n, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			return v, fmt.Errorf("want an unsigned integer: %w", err)
		}
		v = core.UintValue(n)
	case core.KindFloat32:
		x, err := parseNumber(text, 32)
		if err != nil {
			return v, err
		}
		v = core.Float32Value(float32(x))
	case core.KindFloat64:
		x, err := parseNumber(text, 64)
		if err != nil {
			return v, err
		}
		v = core.Float64Value(x)
	case core.KindVec2, core.KindVec3, core.KindVec4, core.KindQuat:
		var parts []jsontext.Value
		if err := json.Unmarshal(raw, &parts); err != nil {
			return v, fmt.Errorf("want an array of numbers: %w", err)
		}
		want := 4
		switch fs.Kind {
		case core.KindVec2:
			want = 2
		case core.KindVec3:
			want = 3
		}
		if len(parts) != want {
			return v, fmt.Errorf("want %d numbers, got %d", want, len(parts))
		}
		var xs [4]float32
		for i, p := range parts {
			x, err := parseNumber(strings.TrimSpace(string(p)), 32)
			if err != nil {
				return v, err
			}
			xs[i] = float32(x)
		}
		switch fs.Kind {
		case core.KindVec2:
			v = core.Vec2Value([2]float32{xs[0], xs[1]})
		case core.KindVec3:
			v = core.Vec3Value([3]float32{xs[0], xs[1], xs[2]})
		case core.KindVec4:
			v = core.Vec4Value(xs)
		default:
			v = core.QuatValue(xs)
		}
	case core.KindUUID:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return v, fmt.Errorf("want a UUID string: %w", err)
		}
		id, err := uuid.Parse(s) // the nil UUID is a valid value: no reference
		if err != nil {
			return v, err
		}
		v = core.UUIDValue(id)
	case core.KindText:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return v, fmt.Errorf("want a string: %w", err)
		}
		t, err := core.NewText(s)
		if err != nil {
			return v, err
		}
		v = core.TextValue(t)
	default:
		return v, fmt.Errorf("field kind %s", fs.Kind)
	}
	return v, fs.ValidateValue(v)
}

// parseNumber parses a JSON number into a float of bitSize bits, refusing
// values that overflow it (JSON has no NaN or Inf).
func parseNumber(text string, bitSize int) (float64, error) {
	if text == "" || !(text[0] == '-' || text[0] >= '0' && text[0] <= '9') {
		return 0, fmt.Errorf("want a number, got %q", text)
	}
	x, err := strconv.ParseFloat(text, bitSize)
	if err != nil {
		return 0, fmt.Errorf("want a finite number: %w", err)
	}
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return 0, fmt.Errorf("want a finite number, got %s", text)
	}
	return x, nil
}

// parseUUID parses a stable ID and refuses the nil UUID.
func parseUUID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return id, err
	}
	if id == (uuid.UUID{}) {
		return id, errors.New("the nil UUID is not an ID")
	}
	return id, nil
}

// jsonUnmarshal and jsonMarshal are encoding/json/v2 with the options
// files use: duplicate names rejected (the default), map keys sorted on
// output.
func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func jsonMarshal(v any) (jsontext.Value, error) { return json.Marshal(v, json.Deterministic(true)) }
