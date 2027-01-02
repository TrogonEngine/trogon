package world

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync/atomic"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// Fields is the method set tools/schemagen generates on a component's
// pointer type. [Define] takes it as a constraint, so only generated
// components can be stored.
type Fields[T any] interface {
	*T
	GetField(id core.FieldID) (core.Value, bool)
	SetField(id core.FieldID, v core.Value) error
	HashState(h *core.StateHasher)
	AppendState(dst []byte, classes core.ClassMask) []byte
	DecodeState(src []byte, classes core.ClassMask) error
}

// Schemed is the value-receiver method tools/schemagen generates on a
// component type.
type Schemed interface {
	Schema() core.ComponentSchema
}

// ComponentType describes one component type to a [Store]: its schema, the
// Go type a backend stores, the key access checks use, and the generated
// methods, reached through a pointer to a stored value boxed in an any.
// Build one with [Define]; it is a plain value, shared by every world.
//
// Backends store components as values of [ComponentType.GoType] and hand
// out pointers to them as an any holding a *T. Boxing a pointer does not
// allocate.
type ComponentType struct {
	schema core.ComponentSchema
	state  core.ComponentSchema // schema without bounds, for loading a world that ran
	// classes holds the persistence classes of the persisted fields; tag
	// marks a component without fields.
	classes   core.ClassMask
	tag       bool
	byteLimit uint64 // upper bound for a snapshot component
	goType    reflect.Type
	key       core.TypeID
	ops       componentOps
}

// componentOps is implemented by typeOps[T, PT] for each component type.
type componentOps interface {
	newValue() any
	init(p any)
	get(p any, f core.FieldID) (core.Value, bool)
	set(p any, f core.FieldID, v core.Value) error
	restore(p any, f core.FieldID, v core.Value) error
	hash(p any, h *core.StateHasher)
	appendState(p any, dst []byte, m core.ClassMask) []byte
	decodeState(p any, src []byte, m core.ClassMask) error
	copyValue(dst, src any)
}

type typeOps[T any, PT Fields[T]] struct {
	def T
}

func (o *typeOps[T, PT]) newValue() any { p := new(T); *p = o.def; return p }
func (o *typeOps[T, PT]) init(p any)    { *p.(*T) = o.def }
func (o *typeOps[T, PT]) get(p any, f core.FieldID) (core.Value, bool) {
	return PT(p.(*T)).GetField(f)
}
func (o *typeOps[T, PT]) set(p any, f core.FieldID, v core.Value) error {
	return PT(p.(*T)).SetField(f, v)
}

// restore uses the RestoreField method that schemagen writes for a component
// whose SetField refuses some of the values its fields can hold.
func (o *typeOps[T, PT]) restore(p any, f core.FieldID, v core.Value) error {
	if r, ok := p.(interface {
		RestoreField(core.FieldID, core.Value) error
	}); ok {
		return r.RestoreField(f, v)
	}
	return o.set(p, f, v)
}
func (o *typeOps[T, PT]) hash(p any, h *core.StateHasher) { PT(p.(*T)).HashState(h) }
func (o *typeOps[T, PT]) appendState(p any, dst []byte, m core.ClassMask) []byte {
	return PT(p.(*T)).AppendState(dst, m)
}
func (o *typeOps[T, PT]) decodeState(p any, src []byte, m core.ClassMask) error {
	return PT(p.(*T)).DecodeState(src, m)
}
func (o *typeOps[T, PT]) copyValue(dst, src any) { *dst.(*T) = *src.(*T) }

// FieldDescriber supplies domain information in addition to a generated
// field's storage type. It runs only when the component is defined. The
// ID, name, layout and defaults still come from the generated schema.
type FieldDescriber interface {
	DescribeField(*core.FieldSchema)
}

// Define builds the ComponentType of a generated component. A newly added
// component holds def: pass the zero value for components whose zero value
// is meaningful, and a sensible default otherwise (the identity for a
// transform).
//
// The schema is read once, here.
func Define[T Schemed, PT Fields[T]](def T) ComponentType {
	ct := ComponentType{
		schema: def.Schema(),
		goType: reflect.TypeFor[T](),
		key:    core.T[T](),
		ops:    &typeOps[T, PT]{def: def},
	}
	if d, ok := any(def).(FieldDescriber); ok {
		for i := range ct.schema.Fields {
			f := &ct.schema.Fields[i]
			desc := *f
			d.DescribeField(&desc)
			f.Reference, f.Enum, f.Flags, f.Colour = desc.Reference, desc.Enum, desc.Flags, desc.Colour
		}
	}
	ct.tag = len(ct.schema.Fields) == 0
	for _, f := range ct.schema.Fields {
		if f.Class.Persisted() {
			ct.classes |= f.Class.Mask()
		}
	}
	return ct
}

// Stored reports whether a use storing the classes in m stores this
// component: when it has a persisted field of a class in m, or no fields
// at all (a tag, whose presence is its data). Derived-only components are
// never stored (they are recomputed); editor-only ones only in scene
// files.
func (c *ComponentType) Stored(m core.ClassMask) bool { return c.tag || c.classes&m != 0 }

// ID returns the component's stable ID.
func (c *ComponentType) ID() core.ComponentID { return c.schema.ID }

// Name returns the component's stable name.
func (c *ComponentType) Name() string { return c.schema.Name }

// Schema returns the component's schema. Read it; do not change it.
func (c *ComponentType) Schema() *core.ComponentSchema { return &c.schema }

// GoType returns the Go type a backend stores. Backends use it once, to
// register the type with their storage; nothing is reflected over at run
// time.
func (c *ComponentType) GoType() reflect.Type { return c.goType }

// AccessKey returns the key a system declares in Reads or Writes (as
// core.T[T]()) to reach this component.
func (c *ComponentType) AccessKey() core.AccessKey {
	return core.AccessKey{Kind: core.AccessComponent, Type: c.key}
}

// New returns a pointer to a new value holding the component's default,
// boxed in an any. It allocates; backends and decoders use it for scratch.
func (c *ComponentType) New() any { return c.ops.newValue() }

// Init sets the stored value p points to to the component's default.
func (c *ComponentType) Init(p any) { c.ops.init(p) }

// GetField reads one field of the value p points to.
func (c *ComponentType) GetField(p any, f core.FieldID) (core.Value, bool) { return c.ops.get(p, f) }

// SetField writes one field of the value p points to.
func (c *ComponentType) SetField(p any, f core.FieldID, v core.Value) error {
	if c.ID() == SiblingOrderComponentID && f == 1 && !validSiblingValue(v) {
		return core.Codef(core.CodeInvalid, "invalid sibling order key")
	}
	if fs, ok := c.schema.Field(f); ok && (fs.Kind == core.KindArray || fs.Enum != "" || fs.Flags != "") {
		if err := fs.ValidateValue(v); err != nil {
			return err
		}
	}
	return c.ops.set(p, f, v)
}

// RestoreField puts back a value that [ComponentType.GetField] read from the
// field. It checks less than SetField, as a system may have left a value there
// that an edit could not.
func (c *ComponentType) RestoreField(p any, f core.FieldID, v core.Value) error {
	return c.ops.restore(p, f, v)
}

// HashState feeds the value's authored and runtime fields to h.
func (c *ComponentType) HashState(p any, h *core.StateHasher) { c.ops.hash(p, h) }

// AppendState appends the value's fields of the classes in m to dst, in the
// binary field encoding.
func (c *ComponentType) AppendState(p any, dst []byte, m core.ClassMask) []byte {
	return c.ops.appendState(p, dst, m)
}

// DecodeState sets the fields held in src.
func (c *ComponentType) DecodeState(p any, src []byte, m core.ClassMask) error {
	return c.ops.decodeState(p, src, m)
}

// Copy copies the value src points to into dst. Both must be of this type.
func (c *ComponentType) Copy(dst, src any) { c.ops.copyValue(dst, src) }

// ErrComponent reports a component type that cannot be registered or is
// not registered.
const ErrComponent core.Error = "world: component type error"

// Types is the set of component types an App stores in its worlds. The
// world plugin creates it in Build and serves it as an App resource
// (*Types); every plugin that declares components registers them from its
// own Build with [Register]. It is changed only on the goroutine that
// drives the App, and only before worlds hold data of a new type.
type Types struct {
	list   []*ComponentType // ascending ID
	byKey  map[core.TypeID]*ComponentType
	assets atomic.Pointer[map[uuid.UUID]string]
}

// SetAssetKinds publishes a complete project index for this set of worlds.
// Scene readers may still be using the previous index on a worker.
func (t *Types) SetAssetKinds(kinds map[uuid.UUID]string) {
	snapshot := maps.Clone(kinds)
	t.assets.Store(&snapshot)
}

// AssetKind reports "asset:<type>" or the empty string for an unknown GUID.
func (t *Types) AssetKind(id uuid.UUID) string {
	if index := t.assets.Load(); index != nil {
		return (*index)[id]
	}
	return ""
}

// NewTypes returns an empty set.
func NewTypes() *Types { return &Types{byKey: map[core.TypeID]*ComponentType{}} }

// Add adds a component type. It fails if its ID, name or Go type is
// already in the set, an array has no valid typed default, or the
// persisted fields could exceed the snapshot size limit.
func (t *Types) Add(ct ComponentType) error {
	if ct.ops == nil {
		return fmt.Errorf("%w: component type not built with Define", ErrComponent)
	}
	if _, ok := t.byKey[ct.key]; ok {
		return fmt.Errorf("%w: Go type %s is already registered", ErrComponent, ct.key)
	}
	i, found := slices.BinarySearchFunc(t.list, ct.schema.ID, func(c *ComponentType, id core.ComponentID) int { return cmp.Compare(c.schema.ID, id) })
	if found {
		return fmt.Errorf("%w: component ID %d is already registered as %q", ErrComponent, ct.schema.ID, t.list[i].schema.Name)
	}
	for _, c := range t.list {
		if c.schema.Name == ct.schema.Name {
			return fmt.Errorf("%w: component name %q is already registered", ErrComponent, ct.schema.Name)
		}
	}
	// Size the wire envelope from the worst valid field contents, not the
	// defaults. Even a single array of text can require a four-byte varint.
	var size uint64
	limit := uint64(MaxComponentBytes)
	var def any
	for _, f := range ct.schema.Fields {
		if f.Kind == core.KindArray {
			if def == nil {
				def = ct.New()
			}
			v, ok := ct.GetField(def, f.ID)
			if !ok || f.ValidateValue(v) != nil {
				return fmt.Errorf("%w: %w: invalid array schema or default for %s.%s", ErrComponent, core.ErrSchema, ct.Name(), f.Name)
			}
			if f.Class.Persisted() {
				limit = MaxArrayComponentBytes
			}
		}
		if f.Class.Persisted() {
			size += uint64(f.MaxEncodedBytes())
		}
	}
	if size > limit {
		return fmt.Errorf("%w: %w: component %q may encode to %d bytes (limit %d)", ErrComponent, core.ErrSchema, ct.Name(), size, limit)
	}
	ct.byteLimit = max(MaxComponentBytes, size)
	ct.state = ct.schema
	ct.state.Fields = slices.Clone(ct.schema.Fields)
	for i := range ct.state.Fields {
		ct.state.Fields[i].HasMin, ct.state.Fields[i].HasMax = false, false
	}
	p := &ct
	t.list = slices.Insert(t.list, i, p)
	t.byKey[ct.key] = p
	return nil
}

// ByID returns the type with the given component ID. It does not allocate.
func (t *Types) ByID(id core.ComponentID) (*ComponentType, bool) {
	i, found := slices.BinarySearchFunc(t.list, id, func(c *ComponentType, id core.ComponentID) int { return cmp.Compare(c.schema.ID, id) })
	if !found {
		return nil, false
	}
	return t.list[i], true
}

// ByName returns the type with the given stable name.
func (t *Types) ByName(name string) (*ComponentType, bool) {
	for _, c := range t.list {
		if c.schema.Name == name {
			return c, true
		}
	}
	return nil, false
}

// ByKey returns the type whose Go type has the given TypeID (core.T[X]()).
// It does not allocate.
func (t *Types) ByKey(key core.TypeID) (*ComponentType, bool) {
	c, ok := t.byKey[key]
	return c, ok
}

// Len returns the number of types.
func (t *Types) Len() int { return len(t.list) }

// At returns the i-th type in ascending ID order.
func (t *Types) At(i int) *ComponentType { return t.list[i] }

// EngineTypes returns the component types this package declares, in ID
// order.
func EngineTypes() []ComponentType {
	return []ComponentType{
		Define[Transform](IdentityTransform()),
		Define[Parent](Parent{}),
		Define[GlobalTransform](IdentityGlobal()),
		Define[EditorInfo](EditorInfo{}),
		Define[Name](Name{}),
		Define[SiblingOrder](SiblingOrder{}),
	}
}

// Register adds engine components to the App's schema registry and the
// world plugin's *Types resource. The entire batch succeeds or neither
// registry changes. Call it from Build, in a plugin that requires the
// "world.store" capability.
func Register(app *core.App, types ...ComponentType) error {
	return registerTypes(app, app.Schemas().RegisterBatch, types)
}

// RegisterGame adds game components to the same store and schema registry
// as Register. The game chooses one ID boundary for all of its packages.
// See [core.SchemaRegistry.RegisterGame].
func RegisterGame(app *core.App, firstGameID core.ComponentID, types ...ComponentType) error {
	return registerTypes(app, func(schemas ...core.ComponentSchema) error {
		return app.Schemas().RegisterGame(firstGameID, schemas...)
	}, types)
}

func registerTypes(app *core.App, publish func(...core.ComponentSchema) error, types []ComponentType) error {
	t, ok := app.Resource[*Types]()
	if !ok {
		return fmt.Errorf("%w: no *world.Types resource; require the %q capability", ErrComponent, Capability)
	}
	// Stage both indexes so even a late Go type collision leaves no schema
	// behind. Keep the Types resource and previously registered types stable.
	next := Types{list: slices.Clone(t.list), byKey: maps.Clone(t.byKey)}
	schemas := make([]core.ComponentSchema, len(types))
	for i, ct := range types {
		if err := next.Add(ct); err != nil {
			// Schema collisions used to fail in the registry first.
			// Keep both error identities for callers checking errors.Is.
			_, sameID := next.ByID(ct.schema.ID)
			_, sameName := next.ByName(ct.schema.Name)
			if sameID || sameName {
				return fmt.Errorf("%w: %w", core.ErrSchema, err)
			}
			return err
		}
		schemas[i] = ct.schema
	}
	if err := publish(schemas...); err != nil {
		return err
	}
	t.list, t.byKey = next.list, next.byKey
	return nil
}

// Capability is what the world plugin provides.
const Capability core.Capability = "world.store"
