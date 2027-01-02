package world

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// EditorComponent is the data Studio needs when the game's Go type isn't
// linked into the editor. The player still uses Define and the generated
// typed accessors. Defaults are ordered like Schema.Fields.
type EditorComponent struct {
	Schema   core.ComponentSchema
	Defaults []core.Value
}

// RegisterEditorComponents installs a source scan as a single change. Call
// only between frames, with no concurrent scene readers. Existing native
// plugins own their types. A source refresh cannot replace one.
func RegisterEditorComponents(app *core.App, first core.ComponentID, defs []EditorComponent) error {
	if len(defs) == 0 {
		return nil
	}
	t := app.MustResource[*Types]()
	batch := NewTypes()
	var update []*ComponentType
	var schemas []core.ComponentSchema
	for _, def := range defs {
		s := def.Schema
		if old, ok := t.ByID(s.ID); ok {
			if _, dynamic := old.ops.(*editorOps); !dynamic {
				if old.Name() == s.Name && old.schema.Fingerprint() == s.Fingerprint() {
					continue
				}
				return fmt.Errorf("%w: %s conflicts with native component %s", ErrComponent, s.Name, old.Name())
			}
			if old.Name() != s.Name {
				return fmt.Errorf("%w: %s already uses %d", ErrComponent, old.Name(), s.ID)
			}
			update = append(update, old)
		}
		if old, ok := t.ByName(s.Name); ok && old.ID() != s.ID {
			return fmt.Errorf("%w: %s already uses %d", ErrComponent, s.Name, old.ID())
		}
		if len(def.Defaults) != len(s.Fields) {
			return fmt.Errorf("%w: missing defaults for %s", ErrComponent, s.Name)
		}
		schemas = append(schemas, s)
	}
	if len(schemas) == 0 {
		return nil
	}
	reg := *app.Schemas()
	if err := reg.ExtendGame(first, schemas...); err != nil {
		return err
	}
	for _, def := range defs {
		if old, ok := t.ByID(def.Schema.ID); ok && old.key != core.EditorComponentKey(def.Schema.ID) {
			continue
		}
		ct, err := editorType(def)
		if err != nil {
			return err
		}
		if err := batch.Add(ct); err != nil {
			return err
		}
	}
	// Ark also allocates two private columns for stable identity and revision.
	if t.Len()+batch.Len()-len(update) > MaxTypeSet-2 {
		return fmt.Errorf("%w: too many component types for the editor", ErrComponent)
	}
	next := Types{list: slices.Clone(t.list), byKey: maps.Clone(t.byKey)}
	for _, ct := range batch.list {
		if _, exists := t.ByID(ct.ID()); !exists {
			if err := next.Add(*ct); err != nil {
				return err
			}
		}
	}
	// Store slots hold stable pointers. New fields are read from the new
	// defaults until first written. No open scene needs to be reconstructed.
	for _, old := range update {
		ct, _ := batch.ByID(old.ID())
		*old = *ct
	}
	t.list, t.byKey = next.list, next.byKey
	*app.Schemas() = reg
	return nil
}

// Each schema ID has its own Ark column. The immutable sorted slice is
// copied on edit, so Ark's shallow copies and history snapshots never alias
// a mutable value. No reflection is used by the compiled game.
type editorOps struct {
	typ      reflect.Type
	schema   core.ComponentSchema
	defaults []SceneField
}

func editorType(def EditorComponent) (ComponentType, error) {
	s := def.Schema
	s.Fields = slices.Clone(s.Fields)
	o := &editorOps{schema: s}
	o.typ = reflect.StructOf([]reflect.StructField{{Name: "Fields", Type: reflect.TypeFor[[]SceneField](), Tag: reflect.StructTag(fmt.Sprintf("component:\"%d\"", s.ID))}})
	ct := ComponentType{schema: s, tag: len(s.Fields) == 0, goType: o.typ, key: core.EditorComponentKey(s.ID), ops: o}
	for i, f := range s.Fields {
		v := def.Defaults[i]
		if err := f.ValidateValue(v); err != nil {
			return ComponentType{}, fmt.Errorf("%s.%s default: %w", s.Name, f.Name, err)
		}
		o.defaults = append(o.defaults, SceneField{ID: f.ID, Value: v})
		if f.Class.Persisted() {
			ct.classes |= f.Class.Mask()
		}
	}
	return ct, nil
}

func editorFields(p any) *[]SceneField {
	return reflect.ValueOf(p).Elem().Field(0).Addr().Interface().(*[]SceneField)
}

func (o *editorOps) newValue() any { p := reflect.New(o.typ).Interface(); o.init(p); return p }

func (o *editorOps) init(p any) { *editorFields(p) = o.defaults }

func (o *editorOps) copyValue(dst, src any) { *editorFields(dst) = *editorFields(src) }

func editorIndex(fs []SceneField, id core.FieldID) (int, bool) {
	return slices.BinarySearchFunc(fs, id, func(f SceneField, id core.FieldID) int { return cmp.Compare(f.ID, id) })
}

func (o *editorOps) get(p any, id core.FieldID) (core.Value, bool) {
	fs := *editorFields(p)
	if i, ok := editorIndex(fs, id); ok {
		return fs[i].Value, true
	}
	if i, ok := editorIndex(o.defaults, id); ok {
		return o.defaults[i].Value, true
	}
	return core.Value{}, false
}

func (o *editorOps) set(p any, id core.FieldID, v core.Value) error {
	f, ok := o.schema.Field(id)
	if !ok {
		return core.UnknownField(o.schema.Name, id)
	}
	if err := f.ValidateValue(v); err != nil {
		return err
	}
	return o.restore(p, id, v)
}

func (o *editorOps) restore(p any, id core.FieldID, v core.Value) error {
	f, ok := o.schema.Field(id)
	if !ok {
		return core.UnknownField(o.schema.Name, id)
	}
	if f.Kind != v.Kind() {
		return core.KindMismatch(o.schema.Name, id, f.Kind, v)
	}
	fs := editorFields(p)
	i, found := editorIndex(*fs, id)
	next := slices.Clone(*fs)
	if found {
		next[i].Value = v
	} else {
		next = slices.Insert(next, i, SceneField{ID: id, Value: v})
	}
	*fs = next
	return nil
}

func (o *editorOps) hash(p any, h *core.StateHasher) {
	h.Uint32(uint32(o.schema.ID))
	for _, f := range o.schema.Fields {
		if core.HashedClasses.Has(f.Class) {
			v, _ := o.get(p, f.ID)
			h.Value(v)
		}
	}
}

func (o *editorOps) appendState(p any, dst []byte, m core.ClassMask) []byte {
	for _, f := range o.schema.Fields {
		if f.Class.Persisted() && m.Has(f.Class) {
			v, _ := o.get(p, f.ID)
			dst = core.AppendField(dst, f.ID, v)
		}
	}
	return dst
}

func (o *editorOps) decodeState(p any, src []byte, m core.ClassMask) error {
	d := core.NewFieldDecoder(src)
	for d.Next() {
		f, ok := o.schema.Field(d.Field())
		if !ok {
			continue
		}
		if !f.Class.Persisted() || !m.Has(f.Class) {
			return core.ClassNotStored(o.schema.Name, f.ID, f.Class)
		}
		if err := o.set(p, f.ID, d.Value()); err != nil {
			return err
		}
	}
	return d.Err()
}
