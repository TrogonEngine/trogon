package worldtest

import "github.com/trogonengine/trogon/foundation/core"

// ArraysComponentID identifies the opt-in, hand-coded array fixture.
const ArraysComponentID core.ComponentID = 60003

// Arrays exercises field arrays without changing the suite's locked schemas.
// Register world.Define(worldtest.NewArrays()) explicitly in a test.
type Arrays [5]core.Array

// NewArrays gives each field a typed empty default.
func NewArrays() Arrays {
	var a Arrays
	for _, f := range a.Schema().Fields {
		v, err := core.NewArray(f.Element, nil)
		if err != nil {
			panic(err)
		}
		a[f.ID-1] = v
	}
	return a
}

// Schema describes all fields in field ID order.
func (Arrays) Schema() core.ComponentSchema {
	return core.ComponentSchema{ID: ArraysComponentID, Name: "worldtest.arrays", Version: 1, Fields: []core.FieldSchema{
		{ID: 1, Name: "values", Kind: core.KindArray, Element: core.KindUint, MaxItems: 8, Class: core.Authored},
		{ID: 2, Name: "points", Kind: core.KindArray, Element: core.KindVec3, MaxItems: 8, Class: core.Authored},
		{ID: 3, Name: "targets", Kind: core.KindArray, Element: core.KindUUID, MaxItems: 8, Class: core.Authored, Reference: "entity"},
		{ID: 4, Name: "meshes", Kind: core.KindArray, Element: core.KindUUID, MaxItems: 8, Class: core.Authored, Reference: "asset:mesh"},
		{ID: 5, Name: "labels", Kind: core.KindArray, Element: core.KindText, MaxItems: core.MaxArrayLen, Class: core.Authored},
	}}
}

// GetField returns the field by ID.
func (a *Arrays) GetField(id core.FieldID) (core.Value, bool) {
	if id == 0 || int(id) > len(a) {
		return core.Value{}, false
	}
	return core.ArrayValue(a[id-1]), true
}

// SetField validates the typed contents before storing the handle.
func (a *Arrays) SetField(id core.FieldID, v core.Value) error {
	s := a.Schema()
	f, ok := s.Field(id)
	if !ok {
		return core.UnknownField(s.Name, id)
	}
	if err := f.ValidateValue(v); err != nil {
		return err
	}
	a[id-1] = v.Array()
	return nil
}

// HashState hashes the contents, independent of interning order.
func (a *Arrays) HashState(h *core.StateHasher) {
	h.Uint32(uint32(ArraysComponentID))
	for _, v := range a {
		h.Value(core.ArrayValue(v))
	}
}

// AppendState encodes all authored arrays.
func (a *Arrays) AppendState(dst []byte, m core.ClassMask) []byte {
	if m.Has(core.Authored) {
		for i, v := range a {
			dst = core.AppendField(dst, core.FieldID(i+1), core.ArrayValue(v))
		}
	}
	return dst
}

// DecodeState accepts known authored fields and skips retired ones.
func (a *Arrays) DecodeState(src []byte, m core.ClassMask) error {
	d := core.NewFieldDecoder(src)
	for d.Next() {
		id := d.Field()
		if id == 0 || int(id) > len(a) {
			continue
		}
		if !m.Has(core.Authored) {
			return core.ClassNotStored("worldtest.arrays", id, core.Authored)
		}
		if err := a.SetField(id, d.Value()); err != nil {
			return err
		}
	}
	return d.Err()
}
