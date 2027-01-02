//go:build agentapi

package agentapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// decodeValue reads a JSON field value of the given kind: a boolean, an
// integer, a number, an array of 2 to 4 numbers for vectors and
// quaternions (x, y, z, w), a UUID string, or a text string of at most
// core.MaxTextLen bytes. Integers are read exactly.
func decodeValue(k core.ValueKind, raw json.RawMessage) (core.Value, error) {
	if len(raw) == 0 {
		return core.Value{}, fmt.Errorf("missing value")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	switch k {
	case core.KindBool:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return core.Value{}, fmt.Errorf("want a boolean")
		}
		return core.BoolValue(b), nil
	case core.KindInt, core.KindUint, core.KindFloat32, core.KindFloat64:
		var n json.Number
		if err := dec.Decode(&n); err != nil {
			return core.Value{}, fmt.Errorf("want a number")
		}
		switch k {
		case core.KindInt:
			i, err := strconv.ParseInt(n.String(), 10, 64)
			if err != nil {
				return core.Value{}, fmt.Errorf("want an integer")
			}
			return core.IntValue(i), nil
		case core.KindUint:
			u, err := strconv.ParseUint(n.String(), 10, 64)
			if err != nil {
				return core.Value{}, fmt.Errorf("want a non-negative integer")
			}
			return core.UintValue(u), nil
		case core.KindFloat32:
			f, err := strconv.ParseFloat(n.String(), 32)
			if err != nil {
				return core.Value{}, fmt.Errorf("want a float32")
			}
			return core.Float32Value(float32(f)), nil
		default:
			f, err := strconv.ParseFloat(n.String(), 64)
			if err != nil {
				return core.Value{}, fmt.Errorf("want a number")
			}
			return core.Float64Value(f), nil
		}
	case core.KindVec2, core.KindVec3, core.KindVec4, core.KindQuat:
		var xs []float32
		if err := json.Unmarshal(raw, &xs); err != nil {
			return core.Value{}, fmt.Errorf("want an array of numbers")
		}
		want := map[core.ValueKind]int{core.KindVec2: 2, core.KindVec3: 3, core.KindVec4: 4, core.KindQuat: 4}[k]
		if len(xs) != want {
			return core.Value{}, fmt.Errorf("want %d numbers, got %d", want, len(xs))
		}
		switch k {
		case core.KindVec2:
			return core.Vec2Value([2]float32(xs)), nil
		case core.KindVec3:
			return core.Vec3Value([3]float32(xs)), nil
		case core.KindVec4:
			return core.Vec4Value([4]float32(xs)), nil
		default:
			return core.QuatValue([4]float32(xs)), nil
		}
	case core.KindUUID:
		var id uuid.UUID
		if err := json.Unmarshal(raw, &id); err != nil {
			return core.Value{}, fmt.Errorf("want a UUID string")
		}
		return core.UUIDValue(id), nil
	case core.KindText:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return core.Value{}, fmt.Errorf("want a string")
		}
		// Checked before interning: a rejected string never enters the table.
		t, err := core.NewText(s)
		if err != nil {
			return core.Value{}, err
		}
		return core.TextValue(t), nil
	}
	return core.Value{}, fmt.Errorf("unsupported kind %s", k)
}

// encodeValue writes a field value as JSON, the inverse of decodeValue.
// A non-finite float, which validation keeps out of commands but runtime
// state could hold, is written as null.
func encodeValue(v core.Value) json.RawMessage {
	return appendValue(nil, v)
}

func appendValue(b []byte, v core.Value) []byte {
	switch v.Kind() {
	case core.KindBool:
		b = strconv.AppendBool(b, v.Bool())
	case core.KindInt:
		b = strconv.AppendInt(b, v.Int(), 10)
	case core.KindUint:
		b = strconv.AppendUint(b, v.Uint(), 10)
	case core.KindFloat32:
		b = appendFloat(b, float64(v.Float32()), 32)
	case core.KindFloat64:
		b = appendFloat(b, v.Float64(), 64)
	case core.KindVec2:
		x := v.Vec2()
		b = appendFloats(b, x[:])
	case core.KindVec3:
		x := v.Vec3()
		b = appendFloats(b, x[:])
	case core.KindVec4:
		x := v.Vec4()
		b = appendFloats(b, x[:])
	case core.KindQuat:
		x := v.Quat()
		b = appendFloats(b, x[:])
	case core.KindUUID:
		b = strconv.AppendQuote(b, v.UUID().String())
	case core.KindText:
		raw, _ := json.Marshal(v.Text().String())
		b = append(b, raw...)
	case core.KindArray:
		a := v.Array()
		return appendArray(b, a.Len(), a.At)
	default:
		b = append(b, "null"...)
	}
	return b
}

func appendFloat(b []byte, f float64, bits int) []byte {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return append(b, "null"...)
	}
	return strconv.AppendFloat(b, f, 'g', -1, bits)
}

func appendFloats(b []byte, xs []float32) []byte {
	b = append(b, '[')
	for i, x := range xs {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendFloat(b, float64(x), 32)
	}
	return append(b, ']')
}

// checkValue checks the world's persistence rules and shares field validation
// with the command bus. A dry run must reject the same values before any
// structural commands are attempted.
func checkValue(f *core.FieldSchema, mode core.WorldMode, v core.Value) string {
	if msg := checkClass(f, mode); msg != "" {
		return msg
	}
	if err := f.ValidateValue(v); err != nil {
		return err.Error()
	}
	return ""
}

func checkClass(f *core.FieldSchema, mode core.WorldMode) string {
	switch {
	case f.Class == core.Derived:
		return fmt.Sprintf("derived field %q cannot be set by commands", f.Name)
	case mode == core.WorldEdit && f.Class == core.Runtime:
		return fmt.Sprintf("runtime field %q cannot be set in an edit world", f.Name)
	case mode == core.WorldPlay && f.Class == core.Editor:
		return fmt.Sprintf("editor field %q cannot be set in a play world", f.Name)
	}
	return ""
}

// each calls fn with every number in v.
func each(v core.Value, fn func(float64)) {
	switch v.Kind() {
	case core.KindInt:
		fn(float64(v.Int()))
	case core.KindUint:
		fn(float64(v.Uint()))
	case core.KindFloat32:
		fn(float64(v.Float32()))
	case core.KindFloat64:
		fn(v.Float64())
	case core.KindVec2:
		for _, x := range v.Vec2() {
			fn(float64(x))
		}
	case core.KindVec3:
		for _, x := range v.Vec3() {
			fn(float64(x))
		}
	case core.KindVec4:
		for _, x := range v.Vec4() {
			fn(float64(x))
		}
	case core.KindQuat:
		for _, x := range v.Quat() {
			fn(float64(x))
		}
	}
}
