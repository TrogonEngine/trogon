package core

import (
	"encoding/binary"
	"fmt"
	"math"
	"uuid"
)

// ValueKind is the type of a component field as the schema, the command bus,
// the serializers and the state hasher see it. Every kind is a plain value
// with no pointers, so command buffers and snapshots cost the collector
// nothing: [Text] and [Array] use interned handles. The zero ValueKind
// is invalid.
type ValueKind uint8

// The field kinds. Integer fields of any width are carried as KindInt or
// KindUint; the generated setter rejects a value that does not fit the Go
// field.
const (
	KindBool    ValueKind = iota + 1 // bool
	KindInt                          // int8 to int64
	KindUint                         // uint8 to uint64
	KindFloat32                      // float32
	KindFloat64                      // float64
	KindVec2                         // [2]float32
	KindVec3                         // [3]float32
	KindVec4                         // [4]float32
	KindQuat                         // [4]float32 as x, y, z, w
	KindUUID                         // a stable entity ID or an asset GUID
	KindText                         // a short string, as a [Text] handle
	KindArray                        // a bounded homogeneous [Array]

	kindCount = iota + 1 // one past the last kind
)

// String returns the kind's name as written in schema tags, schema.lock and
// the exported JSON Schema, such as "vec3".
func (k ValueKind) String() string {
	switch k {
	case KindBool:
		return "bool"
	case KindInt:
		return "int"
	case KindUint:
		return "uint"
	case KindFloat32:
		return "float32"
	case KindFloat64:
		return "float64"
	case KindVec2:
		return "vec2"
	case KindVec3:
		return "vec3"
	case KindVec4:
		return "vec4"
	case KindQuat:
		return "quat"
	case KindUUID:
		return "uuid"
	case KindText:
		return "text"
	case KindArray:
		return "array"
	}
	return fmt.Sprintf("ValueKind(%d)", uint8(k))
}

// size returns the size of the kind's payload in the binary field encoding
// (see [AppendField]), or 0 for an invalid kind or a variable-size
// payload (KindText and KindArray).
func (k ValueKind) size() int {
	switch k {
	case KindBool:
		return 1
	case KindFloat32:
		return 4
	case KindInt, KindUint, KindFloat64, KindVec2:
		return 8
	case KindVec3:
		return 12
	case KindVec4, KindQuat, KindUUID:
		return 16
	}
	return 0
}

// Valid reports whether k is one of the defined kinds.
func (k ValueKind) Valid() bool { return k > 0 && k < kindCount }

// ParseValueKind returns the kind named s, as written by [ValueKind.String].
func ParseValueKind(s string) (ValueKind, bool) {
	for k := ValueKind(1); k < kindCount; k++ {
		if k.String() == s {
			return k, true
		}
	}
	return 0, false
}

// float32Lanes reports how many float32 lanes a kind has, or 0 for a kind
// that is not made of float32 values.
func (k ValueKind) float32Lanes() int {
	switch k {
	case KindFloat32:
		return 1
	case KindVec2:
		return 2
	case KindVec3:
		return 3
	case KindVec4, KindQuat:
		return 4
	}
	return 0
}

// Value is one field value: a kind and up to 16 bytes of payload. It holds
// no pointers and is compared with ==, which compares bits: two NaNs with the
// same bits are equal, and -0 differs from +0.
//
// Build one with the constructor for its kind (such as [Vec3Value]) and
// read it with the accessor for its kind. An accessor called on a value of
// another kind panics: generated code checks the kind first, so a mismatch
// is a programmer error.
//
// The zero Value has no kind and is rejected by validation.
type Value struct {
	kind ValueKind
	a, b uint64
}

// Kind returns the value's kind.
func (v Value) Kind() ValueKind { return v.kind }

// BoolValue returns a KindBool value.
func BoolValue(x bool) Value {
	if x {
		return Value{kind: KindBool, a: 1}
	}
	return Value{kind: KindBool}
}

// IntValue returns a KindInt value.
func IntValue(x int64) Value { return Value{kind: KindInt, a: uint64(x)} }

// UintValue returns a KindUint value.
func UintValue(x uint64) Value { return Value{kind: KindUint, a: x} }

// Float32Value returns a KindFloat32 value.
func Float32Value(x float32) Value {
	return Value{kind: KindFloat32, a: uint64(math.Float32bits(x))}
}

// Float64Value returns a KindFloat64 value.
func Float64Value(x float64) Value { return Value{kind: KindFloat64, a: math.Float64bits(x)} }

// Vec2Value returns a KindVec2 value.
func Vec2Value(x [2]float32) Value { return packFloats(KindVec2, x[0], x[1], 0, 0) }

// Vec3Value returns a KindVec3 value.
func Vec3Value(x [3]float32) Value { return packFloats(KindVec3, x[0], x[1], x[2], 0) }

// Vec4Value returns a KindVec4 value.
func Vec4Value(x [4]float32) Value { return packFloats(KindVec4, x[0], x[1], x[2], x[3]) }

// QuatValue returns a KindQuat value from its x, y, z and w components, in
// that order.
func QuatValue(xyzw [4]float32) Value {
	return packFloats(KindQuat, xyzw[0], xyzw[1], xyzw[2], xyzw[3])
}

// TextValue returns a KindText value.
func TextValue(t Text) Value { return Value{kind: KindText, a: uint64(t)} }

// UUIDValue returns a KindUUID value.
func UUIDValue(id uuid.UUID) Value {
	return Value{kind: KindUUID, a: binary.LittleEndian.Uint64(id[:8]), b: binary.LittleEndian.Uint64(id[8:])}
}

func packFloats(k ValueKind, x, y, z, w float32) Value {
	return Value{
		kind: k,
		a:    uint64(math.Float32bits(x)) | uint64(math.Float32bits(y))<<32,
		b:    uint64(math.Float32bits(z)) | uint64(math.Float32bits(w))<<32,
	}
}

// lane returns float32 lane i (0 to 3) of a float32-based value.
func (v Value) lane(i int) float32 {
	w := v.a
	if i >= 2 {
		w = v.b
	}
	return math.Float32frombits(uint32(w >> (32 * (i & 1))))
}

func (v Value) must(k ValueKind) {
	if v.kind != k {
		panic(fmt.Sprintf("core: Value of kind %s read as %s", v.kind, k))
	}
}

// Bool returns the value of a KindBool value.
func (v Value) Bool() bool { v.must(KindBool); return v.a != 0 }

// Int returns the value of a KindInt value.
func (v Value) Int() int64 { v.must(KindInt); return int64(v.a) }

// Uint returns the value of a KindUint value.
func (v Value) Uint() uint64 { v.must(KindUint); return v.a }

// Float32 returns the value of a KindFloat32 value.
func (v Value) Float32() float32 { v.must(KindFloat32); return v.lane(0) }

// Float64 returns the value of a KindFloat64 value.
func (v Value) Float64() float64 { v.must(KindFloat64); return math.Float64frombits(v.a) }

// Vec2 returns the value of a KindVec2 value.
func (v Value) Vec2() [2]float32 { v.must(KindVec2); return [2]float32{v.lane(0), v.lane(1)} }

// Vec3 returns the value of a KindVec3 value.
func (v Value) Vec3() [3]float32 {
	v.must(KindVec3)
	return [3]float32{v.lane(0), v.lane(1), v.lane(2)}
}

// Vec4 returns the value of a KindVec4 value.
func (v Value) Vec4() [4]float32 {
	v.must(KindVec4)
	return [4]float32{v.lane(0), v.lane(1), v.lane(2), v.lane(3)}
}

// Quat returns the x, y, z and w components of a KindQuat value.
func (v Value) Quat() [4]float32 {
	v.must(KindQuat)
	return [4]float32{v.lane(0), v.lane(1), v.lane(2), v.lane(3)}
}

// UUID returns the value of a KindUUID value.
func (v Value) UUID() uuid.UUID {
	v.must(KindUUID)
	var id uuid.UUID
	binary.LittleEndian.PutUint64(id[:8], v.a)
	binary.LittleEndian.PutUint64(id[8:], v.b)
	return id
}

// Text returns the value of a KindText value.
func (v Value) Text() Text { v.must(KindText); return Text(v.a) }

// finite reports whether every float in v is finite. Values of kinds without
// floats are finite.
func (v Value) finite() bool {
	if v.kind == KindFloat64 {
		f := math.Float64frombits(v.a)
		return !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	for i := range v.kind.float32Lanes() {
		f := float64(v.lane(i))
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

// numbers calls fn with each number in v as a float64, for range checks. It
// reports false for kinds that have no numbers (bool, uuid, text).
func (v Value) numbers(fn func(float64) bool) bool {
	switch v.kind {
	case KindInt:
		return fn(float64(int64(v.a)))
	case KindUint:
		return fn(float64(v.a))
	case KindFloat64:
		return fn(math.Float64frombits(v.a))
	}
	n := v.kind.float32Lanes()
	for i := range n {
		if !fn(float64(v.lane(i))) {
			return false
		}
	}
	return n > 0
}

// fits reports whether an integer v fits in bits bits, where 0 means 64. A
// value of another kind always does.
func (v Value) fits(bits uint8) bool {
	switch {
	case bits == 0:
	case v.kind == KindInt:
		s := 64 - bits
		return v.Int()<<s>>s == v.Int()
	case v.kind == KindUint:
		return v.Uint()>>bits == 0
	}
	return true
}

// canonical returns v with every float in canonical form: each NaN becomes
// the one quiet NaN and -0 becomes +0. The serializers and the state hasher
// use this form, so values that differ only in those bits hash and encode
// alike.
func (v Value) canonical() Value {
	// The lanes a kind does not have are cleared.
	switch v.kind {
	case KindFloat32:
		v.a, v.b = uint64(canonical32(uint32(v.a))), 0
	case KindFloat64:
		v.a = canonical64(v.a)
	case KindVec2:
		v.a, v.b = canonicalLanes(v.a), 0
	case KindVec3:
		v.a, v.b = canonicalLanes(v.a), uint64(canonical32(uint32(v.b)))
	case KindVec4, KindQuat:
		v.a, v.b = canonicalLanes(v.a), canonicalLanes(v.b)
	}
	return v
}

// canonicalLanes is canonical32 on both float32 lanes of w.
func canonicalLanes(w uint64) uint64 {
	return uint64(canonical32(uint32(w))) | uint64(canonical32(uint32(w>>32)))<<32
}

const (
	canonicalNaN32 = 0x7fc00000
	canonicalNaN64 = 0x7ff8000000000000
)

func canonical32(bits uint32) uint32 {
	switch {
	case bits&0x7f800000 == 0x7f800000 && bits&0x007fffff != 0:
		return canonicalNaN32
	case bits == 0x80000000:
		return 0
	}
	return bits
}

func canonical64(bits uint64) uint64 {
	switch {
	case bits&0x7ff0000000000000 == 0x7ff0000000000000 && bits&0x000fffffffffffff != 0:
		return canonicalNaN64
	case bits == 0x8000000000000000:
		return 0
	}
	return bits
}

// String formats the value for messages, such as "vec3(1, 2, 3)".
func (v Value) String() string {
	switch v.kind {
	case KindBool:
		return fmt.Sprintf("bool(%t)", v.a != 0)
	case KindInt:
		return fmt.Sprintf("int(%d)", int64(v.a))
	case KindUint:
		return fmt.Sprintf("uint(%d)", v.a)
	case KindFloat64:
		return fmt.Sprintf("float64(%g)", math.Float64frombits(v.a))
	case KindUUID:
		return fmt.Sprintf("uuid(%s)", v.UUID())
	case KindText:
		return fmt.Sprintf("text(%q)", Text(v.a).String())
	case KindArray:
		return v.Array().String()
	}
	n := v.kind.float32Lanes()
	if n == 0 {
		return "<no value>"
	}
	s := v.kind.String() + "("
	for i := range n {
		if i > 0 {
			s += ", "
		}
		s += fmt.Sprintf("%g", v.lane(i))
	}
	return s + ")"
}
