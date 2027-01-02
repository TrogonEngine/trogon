package world

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"iter"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// ParseArrayItems validates a JSON array without interning values, allowing
// editors and agents to plan a change without consuming table entries.
// For text arrays, values holds TextValue(0) placeholders and texts holds
// the checked strings in the same order. For all other kinds texts is nil.
func ParseArrayItems(f *core.FieldSchema, raw jsontext.Value) (values []core.Value, texts []string, err error) {
	if err := f.ValidateArray(nil); err != nil {
		return nil, nil, err
	}
	d := jsontext.NewDecoder(bytes.NewReader(raw))
	if t, err := d.ReadToken(); err != nil || t.Kind() != '[' {
		return nil, nil, fmt.Errorf("want an array of %s", f.Element)
	}
	item := f.ElementSchema()
	// Bound scratch space even if the source exceeds the field limit.
	for d.PeekKind() != ']' {
		i := len(values)
		if i >= int(f.MaxItems) {
			return nil, nil, fmt.Errorf("array exceeds field limit %d", f.MaxItems)
		}
		r, err := d.ReadValue()
		if err != nil {
			return nil, nil, fmt.Errorf("element %d: %w", i, err)
		}
		if item.Kind == core.KindText {
			var s string
			if r.Kind() != '"' || json.Unmarshal(r, &s) != nil || len(s) > core.MaxTextLen {
				return nil, nil, fmt.Errorf("element %d: want a string of at most %d bytes", i, core.MaxTextLen)
			}
			texts = append(texts, s)
			values = append(values, core.TextValue(0))
			continue
		}
		v, err := ParseJSONValue(&item, r)
		if err != nil {
			return nil, nil, fmt.Errorf("element %d: %w", i, err)
		}
		values = append(values, v)
	}
	if _, err := d.ReadToken(); err != nil {
		return nil, nil, err
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return nil, nil, fmt.Errorf("trailing data after array")
	}
	return values, texts, nil
}

func parseJSONArray(f *core.FieldSchema, raw jsontext.Value) (core.Value, error) {
	values, texts, err := ParseArrayItems(f, raw)
	if err != nil {
		return core.Value{}, err
	}
	var a core.Array
	if f.Element == core.KindText {
		a, err = core.NewTextArray(texts)
	} else {
		a, err = core.NewArray(f.Element, values)
	}
	if err != nil {
		return core.Value{}, err
	}
	return core.ArrayValue(a), nil
}

// AppendUUIDs appends a scalar UUID or each UUID in a field array in order,
// including empty and repeated references. Other values leave dst unchanged.
func AppendUUIDs(dst []uuid.UUID, v core.Value) []uuid.UUID {
	for id := range uuids(v) {
		dst = append(dst, id)
	}
	return dst
}

func uuids(v core.Value) iter.Seq[uuid.UUID] {
	return func(yield func(uuid.UUID) bool) {
		if v.Kind() == core.KindUUID {
			yield(v.UUID())
			return
		}
		if v.Kind() != core.KindArray || v.Array().Element() != core.KindUUID {
			return
		}
		a := v.Array()
		for i := range a.Len() {
			if !yield(a.At(i).UUID()) {
				return
			}
		}
	}
}

// RemapUUIDs replaces the UUIDs selected by replace, preserving the field's
// shape. An unchanged field needs no new entry in the array table.
func RemapUUIDs(v core.Value, replace func(uuid.UUID) (uuid.UUID, bool)) (core.Value, error) {
	var items []core.Value
	i := 0
	for id := range uuids(v) {
		if next, ok := replace(id); ok && next != id {
			if v.Kind() == core.KindUUID {
				return core.UUIDValue(next), nil
			}
			if items == nil {
				a := v.Array()
				items = make([]core.Value, a.Len())
				for j := range items {
					items[j] = a.At(j)
				}
			}
			items[i] = core.UUIDValue(next)
		}
		i++
	}
	if items == nil {
		return v, nil
	}
	a, err := core.NewArray(core.KindUUID, items)
	if err != nil {
		return v, err
	}
	return core.ArrayValue(a), nil
}
