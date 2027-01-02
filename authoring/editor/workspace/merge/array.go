package merge

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/authoring/editor/internal/arraydiff"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func (m *merger) override(path string, a [3]world.DocOverride) world.DocOverride {
	out := a[0]
	out.Value = m.field(path, out.Component, out.Field, [3]jsontext.Value{a[0].Value, a[1].Value, a[2].Value})
	return out
}

// Only descend into declared arrays. Vectors, colours and opaque JSON
// arrays are indivisible fields even if their JSON spelling is identical.
func (m *merger) field(path, component, name string, values [3]jsontext.Value) jsontext.Value {
	reason := "different values"
	if ct, ok := m.types.ByName(component); ok {
		for _, f := range ct.Schema().Fields {
			if f.Name == name && f.Kind == core.KindArray {
				if result, ok := m.positions(path, values); ok {
					return result
				}
				reason = "array order or length changed"
				break
			}
		}
	}
	if m.choose(path, reason, values) == Theirs {
		return values[2]
	}
	return values[1]
}

func shifted(base, side []jsontext.Value) bool {
	return arraydiff.Shifted(len(base), len(side), func(i int) string { return string(base[i]) }, func(i int) string { return string(side[i]) })
}

func (m *merger) positions(path string, values [3]jsontext.Value) (jsontext.Value, bool) {
	var lists [3][]jsontext.Value
	for i, raw := range values {
		if raw.Kind() != '[' || json.Unmarshal(raw, &lists[i]) != nil {
			return nil, false
		}
	}
	b, o, t := lists[0], lists[1], lists[2]
	if shifted(b, o) || shifted(b, t) {
		return nil, false
	}
	// A single appended or truncated tail can coexist with edits to
	// retained positions. Two different resizes or an edit to a removed
	// position require a whole-field choice to avoid creating holes.
	end := len(b)
	tail := o
	if len(o) != end && len(t) != end && len(o) != len(t) {
		return nil, false
	}
	if len(o) == end {
		tail = t
	}
	out := slices.Clone(tail)
	shared := min(len(o), len(t))
	if shared < end {
		for _, side := range lists[1:] {
			if len(side) == end && !slices.EqualFunc(side[shared:], b[shared:], func(a, b jsontext.Value) bool { return bytes.Equal(a, b) }) {
				return nil, false
			}
		}
	}
	for i := range shared {
		if bytes.Equal(o[i], t[i]) || i < end && bytes.Equal(t[i], b[i]) {
			out[i] = o[i]
		} else if i < end && bytes.Equal(o[i], b[i]) {
			out[i] = t[i]
		} else {
			reason := "different values"
			var base jsontext.Value
			if i < end {
				base = b[i]
			} else {
				reason = "concurrent additions"
			}
			out[i] = o[i]
			if m.choose(path+"/"+strconv.Itoa(i), reason, [3]jsontext.Value{base, o[i], t[i]}) == Theirs {
				out[i] = t[i]
			}
		}
	}
	return encoded(out), true
}
