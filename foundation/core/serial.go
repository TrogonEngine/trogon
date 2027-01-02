package core

import (
	"encoding/binary"
	"fmt"
	"math"
)

// ErrEncoding reports malformed binary field data: truncated input, an
// unknown kind, a field ID that is zero or not above the previous one, or a
// bad bool byte.
const ErrEncoding Error = "core: malformed field encoding"

// AppendField appends one field to dst in the binary field encoding that the
// generated serializers use for save games, snapshots and baked scenes, and
// returns the extended buffer.
//
// A field is its ID as an unsigned varint, its kind as one byte, then the
// kind's fixed-size payload in little-endian order with floats in canonical
// form (every NaN as one quiet NaN, -0 as +0): 1 byte for a bool (0 or 1),
// 4 for a float32, 8 for an int, uint, float64 or vec2, 12 for a vec3, and
// 16 for a vec4, quat or UUID. Text is its length as an unsigned varint
// followed by its UTF-8 bytes. Arrays store the element kind byte, an
// unsigned varint count, then scalar payloads in positional order without
// repeated IDs or kind tags. A component's fields are in strictly ascending
// ID order and each field can be read without the schema.
//
// It allocates only when dst has no room. It panics on a Value with no kind
// or a zero id: generated code never writes either.
func AppendField(dst []byte, id FieldID, v Value) []byte {
	if id == 0 || !v.kind.Valid() {
		panic(fmt.Sprintf("core: AppendField(%d, %s)", id, v))
	}
	dst = binary.AppendUvarint(dst, uint64(id))
	dst = append(dst, byte(v.kind))
	if v.kind == KindArray {
		e := v.Array().entry()
		if e.element == 0 {
			panic("core: untyped array")
		}
		dst = append(dst, byte(e.element))
		dst = binary.AppendUvarint(dst, uint64(len(e.values)))
		for _, item := range e.values {
			dst = appendScalar(dst, item)
		}
		return dst
	}
	return appendScalar(dst, v)
}

func appendScalar(dst []byte, v Value) []byte {
	v = v.canonical()
	if v.kind == KindText {
		t := Text(v.a).String()
		dst = binary.AppendUvarint(dst, uint64(len(t)))
		return append(dst, t...)
	}
	switch n := v.kind.size(); n {
	case 1:
		dst = append(dst, byte(v.a))
	case 4:
		dst = binary.LittleEndian.AppendUint32(dst, uint32(v.a))
	case 8:
		dst = binary.LittleEndian.AppendUint64(dst, v.a)
	case 12:
		dst = binary.LittleEndian.AppendUint64(dst, v.a)
		dst = binary.LittleEndian.AppendUint32(dst, uint32(v.b))
	case 16:
		dst = binary.LittleEndian.AppendUint64(dst, v.a)
		dst = binary.LittleEndian.AppendUint64(dst, v.b)
	}
	return dst
}

// FieldDecoder reads fields written by [AppendField]:
//
//	d := core.NewFieldDecoder(src)
//	for d.Next() {
//	    use(d.Field(), d.Value())
//	}
//	if err := d.Err(); err != nil { ... }
//
// It checks everything it reads against the length of src before using it,
// so malformed input yields [ErrEncoding], never a panic or a large
// allocation based on an unchecked count. Decoded floats are canonical.
// Text is interned with [NewText]. Array decoding uses at most [MaxArrayLen]
// temporary values before interning.
type FieldDecoder struct {
	schema *ComponentSchema
	src    []byte
	off    int
	id     FieldID
	val    Value
	err    error
	done   bool
}

// NewFieldDecoder returns a decoder over src.
func NewFieldDecoder(src []byte) FieldDecoder { return FieldDecoder{src: src} }

// NewSchemaFieldDecoder additionally checks registered fields against a
// schema. Reject wrong element kinds, lengths and numeric bounds before
// admitting any part of that array to the process table. Retired fields
// remain readable by ID. Reference targets need a separate world lookup.
func NewSchemaFieldDecoder(src []byte, schema *ComponentSchema) FieldDecoder {
	return FieldDecoder{src: src, schema: schema}
}

// Next reads the next field and reports whether there was one. It returns
// false at the end of the input or at the first malformed field; [FieldDecoder.Err]
// tells which.
func (d *FieldDecoder) Next() bool {
	if d.done || d.off >= len(d.src) {
		d.done = true
		return false
	}
	id, n := binary.Uvarint(d.src[d.off:])
	if n <= 0 || id == 0 || id > math.MaxUint32 || FieldID(id) <= d.id {
		return d.fail("bad field ID at offset %d", d.off)
	}
	off := d.off + n
	if off >= len(d.src) {
		return d.fail("truncated field %d", id)
	}
	kind := ValueKind(d.src[off])
	off++
	var field *FieldSchema
	if d.schema != nil {
		field, _ = d.schema.Field(FieldID(id))
		if field != nil && field.Kind != kind {
			return d.fail("field %d: got %s, expected %s", id, kind, field.Kind)
		}
	}
	if kind == KindArray {
		return d.nextArray(FieldID(id), off, field)
	}
	if kind == KindText {
		return d.nextText(FieldID(id), off)
	}
	if !d.nextFixed(FieldID(id), kind, off) {
		return false
	}
	if field != nil {
		if msg := field.checkValue(d.val); msg != "" {
			return d.fail("field %d: %s", id, msg)
		}
	}
	return true
}

func (d *FieldDecoder) nextFixed(id FieldID, kind ValueKind, off int) bool {
	size := kind.size()
	if size == 0 {
		return d.fail("field %d has unknown kind %d", id, uint8(kind))
	}
	if len(d.src)-off < size {
		return d.fail("truncated field %d", id)
	}
	p := d.src[off : off+size]
	v := Value{kind: kind}
	switch size {
	case 1:
		if p[0] > 1 {
			return d.fail("field %d: bool byte %d", id, p[0])
		}
		v.a = uint64(p[0])
	case 4:
		v.a = uint64(binary.LittleEndian.Uint32(p))
	case 8:
		v.a = binary.LittleEndian.Uint64(p)
	case 12:
		v.a = binary.LittleEndian.Uint64(p)
		v.b = uint64(binary.LittleEndian.Uint32(p[8:]))
	case 16:
		v.a = binary.LittleEndian.Uint64(p)
		v.b = binary.LittleEndian.Uint64(p[8:])
	}
	d.off = off + size
	d.id = FieldID(id)
	d.val = v.canonical()
	return true
}

// nextText reads the payload of a text field that starts at off.
func (d *FieldDecoder) nextText(id FieldID, off int) bool {
	n, k := binary.Uvarint(d.src[off:])
	if k <= 0 {
		return d.fail("truncated field %d", id)
	}
	off += k
	if n > MaxTextLen {
		return d.fail("field %d: text of %d bytes, the limit is %d", id, n, MaxTextLen)
	}
	if uint64(len(d.src)-off) < n {
		return d.fail("truncated field %d", id)
	}
	t, err := NewText(string(d.src[off : off+int(n)]))
	if err != nil {
		return d.fail("field %d: %v", id, err)
	}
	d.off = off + int(n)
	d.id = id
	d.val = TextValue(t)
	return true
}

func (d *FieldDecoder) fail(format string, args ...any) bool {
	d.err = fmt.Errorf("%w: %s", ErrEncoding, fmt.Sprintf(format, args...))
	d.done = true
	return false
}

// Field returns the ID of the field Next last read.
func (d *FieldDecoder) Field() FieldID { return d.id }

// Value returns the value of the field Next last read.
func (d *FieldDecoder) Value() Value { return d.val }

// Err returns the error that stopped Next, or nil if it reached the end of
// the input.
func (d *FieldDecoder) Err() error { return d.err }

// ErrPersistClass reports data that holds a field the use being decoded may
// not store, such as a runtime field in a scene file, or a field whose class
// is not in the mask being encoded.
const ErrPersistClass Error = "core: field not stored by this use"

// FieldError reports a value that cannot be stored in a component field:
// a kind mismatch, an integer that does not fit the Go field, an unknown
// field ID, or a field whose persistence class the use does not store.
// Generated setters and decoders return it.
type FieldError struct {
	Component string
	Field     FieldID
	Msg       string
	Err       error // ErrPersistClass, or nil
}

func (e *FieldError) Error() string {
	return fmt.Sprintf("core: component %q field %d: %s", e.Component, e.Field, e.Msg)
}

// Unwrap returns the sentinel the error wraps, if any.
func (e *FieldError) Unwrap() error { return e.Err }

// KindMismatch returns the error a generated setter returns for a value of
// the wrong kind.
func KindMismatch(component string, field FieldID, want ValueKind, got Value) error {
	return &FieldError{Component: component, Field: field, Msg: "value of kind " + got.kind.String() + " for a " + want.String() + " field"}
}

// IntOverflow returns the error a generated setter returns for an integer
// that does not fit the Go field.
func IntOverflow(component string, field FieldID, got Value) error {
	return &FieldError{Component: component, Field: field, Msg: "value " + got.String() + " does not fit the field"}
}

// UnknownField returns the error a generated setter returns for a field ID
// the component does not have.
func UnknownField(component string, field FieldID) error {
	return &FieldError{Component: component, Field: field, Msg: "no such field"}
}

// ClassNotStored returns the error a generated decoder returns for a field
// whose persistence class is not in the mask being decoded.
func ClassNotStored(component string, field FieldID, class PersistenceClass) error {
	return &FieldError{Component: component, Field: field, Msg: "a " + class.String() + " field is not stored by this use", Err: ErrPersistClass}
}

// MaxEncodedBytes returns the maximum size of one AppendField encoding
// for a validated schema. A component's sum should be accumulated in int64.
func (f FieldSchema) MaxEncodedBytes() int {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], uint64(f.ID)) + 1 // field ID and kind
	kind, count := f.Kind, 1
	if kind == KindArray {
		n += 1 + binary.PutUvarint(buf[:], uint64(f.MaxItems))
		kind, count = f.Element, int(f.MaxItems)
	}
	width := kind.size()
	if kind == KindText {
		width = binary.PutUvarint(buf[:], MaxTextLen) + MaxTextLen
	}
	return n + count*width
}
