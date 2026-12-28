package core

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// ComponentID is a component's stable numeric ID, from its schema
// declaration. It never comes from the Go type name, so a renamed Go type
// keeps its data, and schema.lock keeps an ID from being issued twice. Zero
// is not a valid ID.
type ComponentID uint32

// FieldID is a field's stable numeric ID within its component, from its
// schema tag. Prefab overrides, migrations, commands and the binary encoding
// key on it. Zero is not a valid ID.
type FieldID uint32

// PersistenceClass says where a component field's value is stored (blueprint
// §7). Every field has exactly one. The zero PersistenceClass is invalid.
//
//	Class     Scene files            Save games  Snapshots  State hash
//	Authored  yes                    yes         yes        yes
//	Editor    yes, stripped at bake  no          no         no
//	Runtime   no                     yes         yes        yes
//	Derived   no                     no          no         no (recomputed)
//
// Only Authored and Editor fields carry revisions, appear in undo, and can be
// set by commands in an edit world.
type PersistenceClass uint8

// The persistence classes.
const (
	// Authored is designed data: a transform, a mesh reference, a light
	// colour.
	Authored PersistenceClass = iota + 1
	// Editor is editor-only data: a folder, a colour label, a lock flag.
	Editor
	// Runtime is state the simulation produces: health, door state, a
	// script checkpoint.
	Runtime
	// Derived is recomputed from other data and never stored: a world
	// matrix, bounds, GPU handles.
	Derived

	classCount = iota + 1
)

// String returns the class name as written in schema tags, such as
// "authored".
func (c PersistenceClass) String() string {
	switch c {
	case Authored:
		return "authored"
	case Editor:
		return "editor"
	case Runtime:
		return "runtime"
	case Derived:
		return "derived"
	}
	return fmt.Sprintf("PersistenceClass(%d)", uint8(c))
}

// Valid reports whether c is one of the defined classes.
func (c PersistenceClass) Valid() bool { return c > 0 && c < classCount }

// ParsePersistenceClass returns the class named s, as written by
// [PersistenceClass.String].
func ParsePersistenceClass(s string) (PersistenceClass, bool) {
	for c := PersistenceClass(1); c < classCount; c++ {
		if c.String() == s {
			return c, true
		}
	}
	return 0, false
}

// Persisted reports whether fields of class c are stored anywhere. Derived
// fields are not, so they are not part of a component's persisted layout
// (see [ComponentSchema.Fingerprint]).
func (c PersistenceClass) Persisted() bool { return c.Valid() && c != Derived }

// Revisioned reports whether a write to a field of class c bumps the
// entity's revision and is undoable: true for Authored and Editor.
func (c PersistenceClass) Revisioned() bool { return c == Authored || c == Editor }

// ClassMask is a set of persistence classes. The serializers take one to
// say which fields a use stores.
type ClassMask uint8

// Mask returns the set holding only c.
func (c PersistenceClass) Mask() ClassMask { return 1 << c }

// Has reports whether c is in the set.
func (m ClassMask) Has(c PersistenceClass) bool { return m&c.Mask() != 0 }

// The class sets of the three uses of the one serializer (blueprint §7),
// plus the state hash and baked scenes.
const (
	// ScenePersist is what a scene file stores: authored and editor
	// fields.
	ScenePersist = ClassMask(1<<Authored | 1<<Editor)
	// BakedPersist is what a baked release scene stores: editor fields are
	// stripped.
	BakedPersist = ClassMask(1 << Authored)
	// SavePersist is what a save game stores: authored and runtime fields.
	SavePersist = ClassMask(1<<Authored | 1<<Runtime)
	// SnapshotPersist is what a snapshot (PIE, sim.snapshot, workspace
	// fork) stores: authored and runtime fields.
	SnapshotPersist = ClassMask(1<<Authored | 1<<Runtime)
	// HashedClasses is what the state hash covers: the simulation's
	// authored and runtime fields.
	HashedClasses = ClassMask(1<<Authored | 1<<Runtime)
)

// FieldSchema describes one field of a component.
type FieldSchema struct {
	ID       FieldID
	Name     string // stable name, lowercase snake_case; files and agents use it
	Kind     ValueKind
	Element  ValueKind // KindArray only, never another array
	MaxItems uint32    // KindArray only, inclusive and at most MaxArrayLen
	Class    PersistenceClass
	// Min and Max bound every number in the value, inclusive, when HasMin
	// or HasMax is set. Integer values are compared exactly against
	// these float64 bounds, including above 2^53. For float32 numbers a
	// bound counts as the float32 nearest to it.
	Min, Max       float64
	HasMin, HasMax bool
	Bits           uint8  // integers only: the width of the Go field, 8, 16 or 32; 0 means 64
	Unit           string // such as "m" or "rad"; informational
	Doc            string // one line, for the inspector and agents
	// Semantics refine the existing storage kind without changing the wire
	// layout or the persisted fingerprint. Empty fields have no refinement.
	Reference string // UUID target: "entity" or "asset:<type>"
	Enum      string // uint values starting at zero, names separated by |
	Flags     string // uint bits starting at bit zero, names separated by |
	Colour    bool   // linear RGB (vec3) or RGBA (vec4)
}

// ComponentSchema describes one component type: its stable identity, the
// version of its persisted layout, and its fields. Code generated by
// tools/schemagen builds one per component from the Go struct's schema
// tags; plugins register them with [SchemaRegistry.Register] from Build.
type ComponentSchema struct {
	ID      ComponentID
	Name    string // stable name, dotted lowercase, such as "world.transform"
	Version uint32 // bumped whenever the persisted layout changes
	Doc     string
	Fields  []FieldSchema // in ascending ID order
}

// Fingerprint returns a hash of the component's persisted layout: for each
// persisted (non-derived) field in ID order, its ID, name, kind and class.
// It changes exactly when a change to the fields would change what files
// and saves hold, which is when [ComponentSchema.Version] must be bumped;
// schema.lock records it per version to enforce that.
//
// It is 64-bit FNV-1a over, per persisted field: the ID as four
// little-endian bytes, the name's length as four little-endian bytes, the
// name, the kind as one byte, and the class as one byte. The component's
// name and ID are not part of it. For KindArray only, append the element
// kind byte and the maximum count as four little-endian bytes.
func (s *ComponentSchema) Fingerprint() uint64 {
	h := uint64(fnvOffset64)
	for i := range s.Fields {
		f := &s.Fields[i]
		if !f.Class.Persisted() {
			continue
		}
		h = fnvUint32(h, uint32(f.ID))
		h = fnvString(h, f.Name)
		h = fnvByte(h, byte(f.Kind))
		h = fnvByte(h, byte(f.Class))
		if f.Kind == KindArray {
			h = fnvByte(h, byte(f.Element))
			h = fnvUint32(h, f.MaxItems)
		}
	}
	return h
}

// Field returns the field with the given ID.
func (s *ComponentSchema) Field(id FieldID) (*FieldSchema, bool) {
	// Not slices.BinarySearchFunc: it copies a whole FieldSchema a step, and
	// a restore looks up every field of every component.
	lo, hi := 0, len(s.Fields)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if s.Fields[mid].ID < id {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == len(s.Fields) || s.Fields[lo].ID != id {
		return nil, false
	}
	return &s.Fields[lo], true
}

func fnvByte(h uint64, b byte) uint64 { return (h ^ uint64(b)) * fnvPrime64 }

func fnvUint32(h uint64, v uint32) uint64 {
	for i := range 4 {
		h = fnvByte(h, byte(v>>(8*i)))
	}
	return h
}

func fnvUint64(h uint64, v uint64) uint64 {
	for i := range 8 {
		h = fnvByte(h, byte(v>>(8*i)))
	}
	return h
}

func fnvString(h uint64, s string) uint64 {
	h = fnvUint32(h, uint32(len(s)))
	for i := range len(s) {
		h = fnvByte(h, s[i])
	}
	return h
}

// ErrSchema reports an invalid component schema or a clash with one already
// registered.
const ErrSchema Error = "core: invalid schema"

// validate checks one schema on its own and returns every problem found.
func (s *ComponentSchema) validate() []error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%w: component %q (id %d): %s", ErrSchema, s.Name, s.ID, fmt.Sprintf(format, args...)))
	}
	if s.ID == 0 {
		bad("component ID 0 is reserved")
	}
	if !validStableName(s.Name, '.') {
		bad("name must be dotted lowercase words, such as \"world.transform\"")
	}
	if s.Version == 0 {
		bad("version must be 1 or more")
	}
	for i := range s.Fields {
		f := &s.Fields[i]
		if f.ID == 0 {
			bad("field %q: field ID 0 is reserved", f.Name)
		}
		if i > 0 && s.Fields[i-1].ID >= f.ID {
			bad("field %q: fields must be in strictly ascending ID order", f.Name)
		}
		if !validStableName(f.Name, '_') {
			bad("field ID %d: name %q must be lowercase snake_case", f.ID, f.Name)
		}
		for j := range i {
			if s.Fields[j].Name == f.Name {
				bad("field name %q is used twice", f.Name)
			}
		}
		if !f.Kind.Valid() {
			bad("field %q: invalid kind %s", f.Name, f.Kind)
		}
		if !f.Class.Valid() {
			bad("field %q: invalid persistence class %s", f.Name, f.Class)
		}
		if f.Kind == KindArray {
			if !f.Element.Valid() || f.Element == KindArray || f.MaxItems == 0 || f.MaxItems > MaxArrayLen {
				bad("field %q: arrays require a scalar or vector kind and a limit in [1, %d]", f.Name, MaxArrayLen)
				continue
			}
			item := f.ElementSchema()
			f = &item
		} else if f.Element != 0 || f.MaxItems != 0 {
			bad("field %q: only arrays have element types and item limits", f.Name)
		}
		if msg := f.checkSemantics(); msg != "" {
			bad("field %q: %s", f.Name, msg)
		}
		if (f.HasMin || f.HasMax) && (f.Kind == KindBool || f.Kind == KindUUID || f.Kind == KindText) {
			bad("field %q: a %s field cannot have a range", f.Name, f.Kind)
		}
		if f.Bits != 0 && (f.Kind != KindInt && f.Kind != KindUint || f.Bits != 8 && f.Bits != 16 && f.Bits != 32) {
			bad("field %q: a %s field cannot be %d bits wide", f.Name, f.Kind, f.Bits)
		}
		if f.HasMin && f.HasMax && f.Min > f.Max {
			bad("field %q: min %g is above max %g", f.Name, f.Min, f.Max)
		}
		if (f.HasMin && (math.IsNaN(f.Min) || math.IsInf(f.Min, 0))) || (f.HasMax && (math.IsNaN(f.Max) || math.IsInf(f.Max, 0))) {
			bad("field %q: range bounds must be finite", f.Name)
		}
	}
	return errs
}

// validStableName reports whether s is lowercase ASCII words separated by
// sep, with digits allowed after the first letter of a word.
func validStableName(s string, sep byte) bool {
	if s == "" {
		return false
	}
	for _, word := range strings.Split(s, string(sep)) {
		if word == "" || word[0] < 'a' || word[0] > 'z' {
			return false
		}
		for i := 1; i < len(word); i++ {
			c := word[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && !(sep == '.' && c == '_') {
				return false
			}
		}
	}
	return true
}

// SchemaRegistry holds the schema of every component type an App knows
// (blueprint §2, §7). The command bus validates commands against it, the
// replay header carries its hash, the inspector and agents read it, and
// [SchemaRegistry.ExportJSONSchema] turns it into JSON Schema.
//
// Plugins register their components from Build, with the RegisterSchemas
// function tools/schemagen generates. The registry is not synchronized; it
// is changed only on the goroutine that drives the App.
//
// The zero SchemaRegistry is empty and ready to use.
type SchemaRegistry struct {
	comps       []ComponentSchema // in ascending ID order
	byName      map[string]ComponentID
	firstGameID ComponentID // zero until a game namespace is declared
}

// Register adds a component schema. It fails with [ErrSchema], listing
// every problem, if the schema is invalid or its ID or name is already
// registered. The registry keeps its own copy of the schema. Once a
// game namespace is declared, Register accepts engine IDs only.
func (r *SchemaRegistry) Register(s ComponentSchema) error {
	return r.register(s, 0)
}

// RegisterBatch registers engine schemas together. On any error the registry
// is unchanged, including its name index and replay hash.
func (r *SchemaRegistry) RegisterBatch(schemas ...ComponentSchema) error {
	return r.registerBatch(0, schemas)
}

// RegisterGame registers a game's schemas atomically. The caller supplies
// the lowest ID reserved for the game. This boundary must be nonzero and
// the same for every game package in the registry. Existing and future
// engine IDs must be below it, regardless of plugin registration order.
func (r *SchemaRegistry) RegisterGame(firstGameID ComponentID, schemas ...ComponentSchema) error {
	if firstGameID == 0 {
		return fmt.Errorf("%w: game component range cannot start at ID 0", ErrSchema)
	}
	if r.firstGameID != 0 && r.firstGameID != firstGameID {
		return fmt.Errorf("%w: game component range already starts at ID %d, got %d", ErrSchema, r.firstGameID, firstGameID)
	}
	if n := len(r.comps); r.firstGameID == 0 && n > 0 && r.comps[n-1].ID >= firstGameID {
		return fmt.Errorf("%w: game range starting at %d overlaps engine component ID %d", ErrSchema, firstGameID, r.comps[n-1].ID)
	}
	return r.registerBatch(firstGameID, schemas)
}

func (r *SchemaRegistry) registerBatch(firstGameID ComponentID, schemas []ComponentSchema) error {
	// Register never edits a previously registered component's fields.
	next := *r
	next.comps = slices.Clone(r.comps)
	next.byName = maps.Clone(r.byName)
	var errs []error
	for _, s := range schemas {
		if err := next.register(s, firstGameID); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) != 0 {
		return errors.Join(errs...)
	}
	if firstGameID != 0 {
		next.firstGameID = firstGameID
	}
	*r = next
	return nil
}

func (r *SchemaRegistry) register(s ComponentSchema, firstGameID ComponentID) error {
	errs := s.validate()
	if firstGameID == 0 && r.firstGameID != 0 && s.ID >= r.firstGameID {
		errs = append(errs, fmt.Errorf("%w: engine component %q (ID %d) is in the game range starting at %d", ErrSchema, s.Name, s.ID, r.firstGameID))
	}
	if s.ID < firstGameID {
		errs = append(errs, fmt.Errorf("%w: game component %q (ID %d) is below %d", ErrSchema, s.Name, s.ID, firstGameID))
	}
	if _, ok := r.index(s.ID); ok && s.ID != 0 {
		errs = append(errs, fmt.Errorf("%w: component ID %d is already registered", ErrSchema, s.ID))
	}
	if id, ok := r.byName[s.Name]; ok {
		errs = append(errs, fmt.Errorf("%w: component name %q is already registered with ID %d", ErrSchema, s.Name, id))
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	s.Fields = slices.Clone(s.Fields)
	i, _ := r.index(s.ID)
	r.comps = slices.Insert(r.comps, i, s)
	if r.byName == nil {
		r.byName = make(map[string]ComponentID)
	}
	r.byName[s.Name] = s.ID
	return nil
}

func (r *SchemaRegistry) index(id ComponentID) (int, bool) {
	return slices.BinarySearchFunc(r.comps, id, func(c ComponentSchema, id ComponentID) int { return cmp.Compare(c.ID, id) })
}

// Component returns the schema registered under id. The result points into
// the registry: read it, do not change it. It does not allocate.
func (r *SchemaRegistry) Component(id ComponentID) (*ComponentSchema, bool) {
	i, ok := r.index(id)
	if !ok {
		return nil, false
	}
	return &r.comps[i], true
}

// ComponentByName returns the schema registered under a stable name.
func (r *SchemaRegistry) ComponentByName(name string) (*ComponentSchema, bool) {
	id, ok := r.byName[name]
	if !ok {
		return nil, false
	}
	return r.Component(id)
}

// Field returns the schema of one field. It does not allocate.
func (r *SchemaRegistry) Field(c ComponentID, f FieldID) (*FieldSchema, bool) {
	s, ok := r.Component(c)
	if !ok {
		return nil, false
	}
	return s.Field(f)
}

// Len returns the number of registered components.
func (r *SchemaRegistry) Len() int { return len(r.comps) }

// Components returns a copy of every registered schema in ascending ID
// order.
func (r *SchemaRegistry) Components() []ComponentSchema {
	out := make([]ComponentSchema, len(r.comps))
	for i, c := range r.comps {
		c.Fields = slices.Clone(c.Fields)
		out[i] = c
	}
	return out
}

// Hash returns a hash of the whole registry's persisted layout: for each
// component in ID order, its ID, name, version and [ComponentSchema.Fingerprint].
// The replay header carries it as the schema hash: a recording made against
// different persisted schemas cannot be verified. It is 64-bit FNV-1a.
func (r *SchemaRegistry) Hash() uint64 {
	h := uint64(fnvOffset64)
	for i := range r.comps {
		c := &r.comps[i]
		h = fnvUint32(h, uint32(c.ID))
		h = fnvString(h, c.Name)
		h = fnvUint32(h, c.Version)
		h = fnvUint64(h, c.Fingerprint())
	}
	return h
}

// ValidateValue checks kind, finiteness, width, range, enum values and flag bits
// using the same rules as the command bus. Resolving a reference target
// also requires the world or asset catalog.
func (f *FieldSchema) ValidateValue(v Value) error {
	if msg := f.checkValue(v); msg != "" {
		return fmt.Errorf("field %q: %s", f.Name, msg)
	}
	return nil
}

// checkValue returns the first problem, or "" if v is acceptable.
func (f *FieldSchema) checkValue(v Value) string {
	if v.kind != f.Kind {
		return "value of kind " + v.kind.String() + " for a " + f.Kind.String() + " field"
	}
	if v.kind == KindArray {
		e := v.Array().entry()
		return f.checkArray(e.element, e.values)
	}
	if !v.finite() {
		return "NaN or infinite value"
	}
	if !v.fits(f.Bits) {
		return fmt.Sprintf("value %s does not fit in %d bits", v, f.Bits)
	}
	if v.kind == KindUint {
		if f.Enum != "" && v.Uint() > uint64(strings.Count(f.Enum, "|")) {
			return "enum value is out of range"
		}
		if f.Flags != "" && v.Uint()>>(1+strings.Count(f.Flags, "|")) != 0 {
			return "value sets an unnamed flag bit"
		}
	}
	if f.HasMin || f.HasMax {
		if !f.inRange(v) {
			return "value " + v.String() + " is out of range" + f.rangeString()
		}
	}
	return ""
}

// Round bounds toward the allowed integers. Converting the value to
// float64 instead would accept adjacent integers above 2^53.
func (f *FieldSchema) inRange(v Value) bool {
	switch v.kind {
	case KindUint:
		x := v.Uint()
		if f.HasMin && (f.Min >= 0x1p64 || f.Min > 0 && x < uint64(math.Ceil(f.Min))) {
			return false
		}
		if f.HasMax && (f.Max < 0 || f.Max < 0x1p64 && x > uint64(math.Floor(f.Max))) {
			return false
		}
	case KindInt:
		x := v.Int()
		if f.HasMin && (f.Min >= 0x1p63 || f.Min > -0x1p63 && x < int64(math.Ceil(f.Min))) {
			return false
		}
		if f.HasMax && (f.Max < -0x1p63 || f.Max < 0x1p63 && x > int64(math.Floor(f.Max))) {
			return false
		}
	default:
		lo, hi := f.Min, f.Max
		if v.kind != KindFloat64 {
			// The nearest float32 to a limit such as 0.01 may lie outside it.
			lo, hi = float64(float32(lo)), float64(float32(hi))
		}
		return v.numbers(func(x float64) bool {
			return (!f.HasMin || x >= lo) && (!f.HasMax || x <= hi)
		})
	}
	return true
}

func (f *FieldSchema) rangeString() string {
	switch {
	case f.HasMin && f.HasMax:
		return fmt.Sprintf(" [%g, %g]", f.Min, f.Max)
	case f.HasMin:
		return fmt.Sprintf(" [%g, +inf)", f.Min)
	case f.HasMax:
		return fmt.Sprintf(" (-inf, %g]", f.Max)
	}
	return ""
}
