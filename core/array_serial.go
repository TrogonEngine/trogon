package core

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

func (d *FieldDecoder) nextArray(id FieldID, off int, field *FieldSchema) bool {
	if off == len(d.src) {
		return d.fail("field %d: missing array element kind", id)
	}
	element := ValueKind(d.src[off])
	off++
	if !element.Valid() || element == KindArray {
		return d.fail("field %d: invalid array element %s", id, element)
	}
	n, k := binary.Uvarint(d.src[off:])
	if k <= 0 || n > MaxArrayLen {
		return d.fail("field %d: invalid array length", id)
	}
	if field != nil && (element != field.Element || n > uint64(field.MaxItems)) {
		return d.fail("field %d: expected %s array with at most %d elements", id, field.Element, field.MaxItems)
	}
	off += k
	// Each text needs at least one length byte, even the empty string.
	if n > uint64((len(d.src)-off)/max(1, element.size())) {
		return d.fail("field %d: truncated array", id)
	}
	values := make([]Value, int(n))
	var a Array
	var err error
	if element == KindText {
		start := off
		// Validate the entire array before interning even its first string.
		for i := range values {
			size, k := binary.Uvarint(d.src[off:])
			if k <= 0 || size > MaxTextLen || uint64(len(d.src)-off-k) < size || !utf8.Valid(d.src[off+k:off+k+int(size)]) {
				return d.fail("field %d: invalid text at element %d", id, i)
			}
			off += k + int(size)
		}
		src := d.src[start:off]
		a, err = arrays.internText(values, func(_ int) string {
			n, k := binary.Uvarint(src)
			part := src[k : k+int(n)]
			src = src[k+int(n):]
			return string(part)
		})
	} else {
		tmp := FieldDecoder{src: d.src, off: off}
		for i := range values {
			if !tmp.nextFixed(id, element, tmp.off) || !tmp.val.finite() {
				return d.fail("field %d: invalid element %d", id, i)
			}
			values[i] = tmp.val
		}
		off = tmp.off
		if field != nil {
			if msg := field.checkArray(element, values); msg != "" {
				return d.fail("field %d: %s", id, msg)
			}
		}
		arrays.mu.Lock()
		a, err = arrays.intern(element, values)
		arrays.mu.Unlock()
	}
	if err != nil {
		d.err = fmt.Errorf("field %d: %w", id, err)
		d.done = true
		return false
	}
	d.id, d.off, d.val = id, off, ArrayValue(a)
	return true
}

// NewTextArray validates every string before retaining any of them. It
// admits the strings and their array under the same array quota check.
// Callers should also enforce their field-specific MaxItems limit.
func NewTextArray(items []string) (Array, error) {
	if len(items) > MaxArrayLen {
		return Array{}, arrayError(CodeInvalid, "text array exceeds length limit")
	}
	for i, s := range items {
		if len(s) > MaxTextLen || !utf8.ValidString(s) {
			return Array{}, arrayError(CodeInvalid, fmt.Sprintf("element %d: invalid text", i))
		}
	}
	return arrays.internText(make([]Value, len(items)), func(i int) string { return items[i] })
}

// internText receives prevalidated payloads. Once capacity is exhausted,
// only existing strings could be part of an existing array. Do not grow
// the independent text table for an array that could never fit.
func (t *arrayTable) internText(values []Value, at func(int) string) (Array, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fits := t.fits(len(values))
	for i := range values {
		part := at(i)
		var text Text
		if fits {
			text = MustText(part)
		} else {
			texts.mu.RLock()
			found, ok := texts.ids[part]
			texts.mu.RUnlock()
			if !ok {
				return Array{}, arrayError(CodeQuota, "process array table is full")
			}
			text = found
		}
		values[i] = TextValue(text)
	}
	return t.intern(KindText, values)
}
