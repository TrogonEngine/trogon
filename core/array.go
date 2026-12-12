package core

import (
	"fmt"
	"slices"
	"sync"
)

// MaxArrayLen bounds a single field, including before a decoder allocates
// its temporary buffer. Schemas must declare a limit no larger than this.
const MaxArrayLen = 1 << 16

// Process limits for distinct arrays and their combined element payload.
// Handles can outlive any one world or history, so entries are never evicted.
// The limits bound retained Value data to 24 MiB on 64-bit platforms, plus
// table overhead. Referenced text belongs to the separate Text table.
const (
	maxArrays             = 1 << 16
	emptyArrayBit  uint32 = 1 << 31
	maxArrayValues        = 1 << 20
)

// ErrArray reports invalid array contents or exhausted array storage.
// Check CodeOf for CodeInvalid versus CodeQuota.
const ErrArray Error = "core: bad array"

// Array is an immutable, comparable handle to a homogeneous field value.
// Copies share the same contents. Its zero value is untyped and invalid.
// Use NewArray(kind, nil) for a typed empty array. Only the contents are
// ever written to a scene or fed to the simulation hash.
type Array struct{ id uint32 }

type arrayEntry struct {
	element ValueKind
	values  []Value
	next    Array // distinct sequences sharing a lookup hash
}

type arrayTable struct {
	mu      sync.RWMutex
	index   map[uint64]Array
	entries []arrayEntry
	total   int
}

var arrays arrayTable

// ArrayTableLen returns the number of distinct arrays retained by the
// process. Typed empty arrays are encoded directly and consume no quota.
func ArrayTableLen() int {
	arrays.mu.RLock()
	defer arrays.mu.RUnlock()
	return len(arrays.entries)
}

func arrayError(code ErrorCode, msg string) error {
	return &CodedError{Code: code, Msg: msg, Err: ErrArray}
}

// NewArray copies values into the process table, or returns an existing
// equal array. Nested arrays and non-finite elements are rejected. Validate
// field-specific limits with FieldSchema.ValidateArray before interning
// input from an editor or agent.
func NewArray(element ValueKind, values []Value) (Array, error) {
	f := FieldSchema{Kind: KindArray, Element: element, MaxItems: MaxArrayLen}
	if err := f.ValidateArray(values); err != nil {
		return Array{}, err
	}
	arrays.mu.Lock()
	defer arrays.mu.Unlock()
	return arrays.intern(element, values)
}

func (t *arrayTable) fits(n int) bool {
	return len(t.entries) < maxArrays && n <= maxArrayValues-t.total
}

// The caller holds the write lock. Compare the entire sequence before
// reusing an entry, including if a collision occurs at the retention limit.
func (t *arrayTable) intern(element ValueKind, values []Value) (Array, error) {
	// Reserve typed defaults even when a process has filled its table.
	if len(values) == 0 {
		return Array{id: emptyArrayBit | uint32(element)}, nil
	}
	h := NewStateHasher(uint64(element))
	for _, v := range values {
		// Internal table lookup compares raw Value bits, like ==. This is
		// separate from the portable, canonical StateHasher.Value stream.
		h.word(v.a)
		h.word(v.b)
	}
	key := h.Sum64()
	for a := t.index[key]; a.id != 0; {
		e := t.entries[a.id-1]
		if e.element == element && slices.Equal(e.values, values) {
			return a, nil
		}
		a = e.next
	}
	if !t.fits(len(values)) {
		return Array{}, arrayError(CodeQuota, "process array table is full")
	}
	if t.index == nil {
		t.index = make(map[uint64]Array)
	}
	t.entries = append(t.entries, arrayEntry{element: element, values: slices.Clone(values), next: t.index[key]})
	t.total += len(values)
	a := Array{id: uint32(len(t.entries))}
	t.index[key] = a
	return a, nil
}

// entry copies the slice header under the lock. The immutable backing
// storage remains valid after unlocking and is never returned to callers.
func (a Array) entry() arrayEntry {
	if a.id == 0 || a.id&emptyArrayBit != 0 {
		return arrayEntry{element: ValueKind(a.id &^ emptyArrayBit)}
	}
	arrays.mu.RLock()
	e := arrays.entries[a.id-1]
	arrays.mu.RUnlock()
	return e
}

// Element returns the kind shared by all elements, including for an empty array.
func (a Array) Element() ValueKind { return a.entry().element }

// Len returns the number of elements.
func (a Array) Len() int { return len(a.entry().values) }

// At returns a copy of element i. Like indexing a slice it panics outside [0, Len).
func (a Array) At(i int) Value { return a.entry().values[i] }

// String describes the shape without printing a process-local handle.
func (a Array) String() string {
	e := a.entry()
	return fmt.Sprintf("array<%s>(%d)", e.element, len(e.values))
}

// ArrayValue returns a KindArray value.
func ArrayValue(a Array) Value { return Value{kind: KindArray, a: uint64(a.id)} }

// Array returns the immutable contents of a KindArray value.
func (v Value) Array() Array { v.must(KindArray); return Array{id: uint32(v.a)} }

// ElementSchema projects an array's constraints onto one element. All
// semantic metadata applies to elements, including reference types.
func (f FieldSchema) ElementSchema() FieldSchema {
	f.Kind, f.Element, f.MaxItems = f.Element, 0, 0
	return f
}

// ValidateArray checks a candidate without retaining it. A dry run can
// therefore validate a complete edit even when the array table is full.
func (f *FieldSchema) ValidateArray(values []Value) error {
	if msg := f.checkArray(f.Element, values); msg != "" {
		return arrayError(CodeInvalid, msg)
	}
	return nil
}

func (f *FieldSchema) checkArray(element ValueKind, values []Value) string {
	if f.Kind != KindArray || !element.Valid() || element == KindArray || element != f.Element {
		return "invalid array element kind"
	}
	if f.MaxItems == 0 || f.MaxItems > MaxArrayLen {
		return "invalid array limit"
	}
	if len(values) > int(f.MaxItems) {
		return fmt.Sprintf("array length %d exceeds field limit %d", len(values), f.MaxItems)
	}
	item := f.ElementSchema()
	for i, v := range values {
		if msg := item.checkValue(v); msg != "" {
			return fmt.Sprintf("element %d: %s", i, msg)
		}
		if element == KindText && v.a != 0 && v.Text().String() == "" {
			return fmt.Sprintf("element %d: invalid text handle", i)
		}
	}
	return ""
}
