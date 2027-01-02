package core_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func arrayOf(t testing.TB, kind core.ValueKind, values ...core.Value) core.Value {
	t.Helper()
	a, err := core.NewArray(kind, values)
	if err != nil {
		t.Fatal(err)
	}
	return core.ArrayValue(a)
}

func TestArrayImmutable(t *testing.T) {
	// Preserve the existing layout even on targets with four-byte alignment.
	if reflect.TypeFor[core.Value]().Size() != reflect.TypeFor[struct {
		Kind core.ValueKind
		A, B uint64
	}]().Size() {
		t.Fatal("Value grew")
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[core.Value](), reflect.TypeFor[core.Array]()} {
		for i := range typ.NumField() {
			switch typ.Field(i).Type.Kind() {
			case reflect.Uint8, reflect.Uint32, reflect.Uint64:
			default:
				t.Fatal(typ.Field(i))
			}
		}
	}
	if k, ok := core.ParseValueKind("array"); !ok || k != core.KindArray {
		t.Fatal(k)
	}
	items := []core.Value{core.UintValue(1), core.UintValue(math.MaxUint64)}
	v := arrayOf(t, core.KindUint, items...)
	items[0] = core.UintValue(9)
	a := v.Array()
	if a.Len() != 2 || a.At(0).Uint() != 1 || a.Element() != core.KindUint || a.At(1).Uint() != math.MaxUint64 {
		t.Fatal("mutable or truncated array", v)
	}
	if arrayOf(t, core.KindUint, items...) == v || arrayOf(t, core.KindUint, a.At(0), a.At(1)) != v {
		t.Fatal("incorrect deduplication")
	}
	if arrayOf(t, core.KindUint) == arrayOf(t, core.KindBool) {
		t.Fatal("untyped empty")
	}
	for _, tc := range []struct {
		k      core.ValueKind
		values []core.Value
	}{
		{0, nil}, {core.KindArray, []core.Value{v}}, {core.KindArray, nil},
		{core.KindBool, items}, {core.KindUint, make([]core.Value, core.MaxArrayLen+1)},
		{core.KindFloat64, []core.Value{core.Float64Value(math.NaN())}},
		{core.KindVec2, []core.Value{core.Vec2Value([2]float32{0, float32(math.Inf(-1))})}},
		{core.KindText, []core.Value{core.TextValue(core.Text(math.MaxUint64))}},
	} {
		if _, err := core.NewArray(tc.k, tc.values); !errors.Is(err, core.ErrArray) || core.CodeOf(err) != core.CodeInvalid {
			t.Fatal(tc.k, err)
		}
	}
}

func TestArrayConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	var got [32]core.Array
	for i := range got {
		wg.Go(func() {
			items := []core.Value{core.IntValue(-777), core.IntValue(int64(i))}
			for range 50 {
				if _, err := core.NewArray(core.KindInt, items); err != nil {
					t.Error(err)
					return
				}
				a, err := core.NewArray(core.KindInt, items[:1])
				if err != nil || a.At(0) != items[0] {
					t.Error("read during insert", err)
					return
				}
				got[i] = a
			}
		})
	}
	wg.Wait()
	for _, a := range got {
		if a != got[0] {
			t.Fatal("concurrent duplicate")
		}
	}
}

func TestArrayRoundTrip(t *testing.T) {
	values := []core.Value{core.BoolValue(true), core.IntValue(math.MinInt64), core.UintValue(math.MaxUint64),
		core.Float32Value(.25), core.Float64Value(-1.25), core.Vec2Value([2]float32{1, 2}),
		core.Vec3Value([3]float32{1, 2, 3}), core.Vec4Value([4]float32{1, 2, 3, 4}),
		core.QuatValue([4]float32{1, 0, 0, 0}), core.UUIDValue(entA), core.TextValue(core.MustText("água"))}
	var wire []byte
	var want []core.Value
	for _, v := range values {
		for _, a := range []core.Value{arrayOf(t, v.Kind()), arrayOf(t, v.Kind(), v, v)} {
			want = append(want, a)
			wire = core.AppendField(wire, core.FieldID(len(want)), a)
		}
	}
	d := core.NewFieldDecoder(wire)
	for i, v := range want {
		if !d.Next() || d.Field() != core.FieldID(i+1) || d.Value() != v {
			t.Fatalf("item %d, value %v, err %v", i, d.Value(), d.Err())
		}
	}
	if d.Next() || d.Err() != nil {
		t.Fatal(d.Err())
	}
}

func TestArrayPortableEncoding(t *testing.T) {
	text := core.TextValue(core.MustText("flow"))
	v := arrayOf(t, core.KindText, text, text)
	wire := core.AppendField(nil, 1, v)
	want := []byte{1, byte(core.KindArray), byte(core.KindText), 2, 4, 'f', 'l', 'o', 'w', 4, 'f', 'l', 'o', 'w'}
	if !bytes.Equal(wire, want) {
		t.Fatalf("encoded %x", wire)
	}
	h, manual := core.NewStateHasher(0), core.NewStateHasher(0)
	h.Value(v)
	manual.Uint32(uint32(core.KindArray))
	manual.Uint32(uint32(core.KindText))
	manual.Uint32(2)
	manual.Value(text)
	manual.Value(text)
	if h.Sum64() != manual.Sum64() {
		t.Fatal("hashed a handle")
	}
	if n := testing.AllocsPerRun(100, func() { h.Value(v); wire = core.AppendField(wire[:0], 1, v) }); n != 0 {
		t.Fatal("hash/encode allocations", n)
	}
	a := arrayOf(t, core.KindFloat64, core.Float64Value(math.Copysign(0, -1)))
	b := arrayOf(t, core.KindFloat64, core.Float64Value(0))
	h, manual = core.NewStateHasher(0), core.NewStateHasher(0)
	h.Value(a)
	manual.Value(b)
	if !bytes.Equal(core.AppendField(nil, 1, a), core.AppendField(nil, 1, b)) || h.Sum64() != manual.Sum64() {
		t.Fatal("non-canonical -0")
	}
}

func TestArrayMalformed(t *testing.T) {
	const array = byte(core.KindArray)
	const text = byte(core.KindText)
	bad := [][]byte{
		{1, array}, {1, array, array, 0}, {1, array, 0, 0}, {1, array, 200, 1},
		{1, array, byte(core.KindBool), 1, 2}, {1, array, byte(core.KindUint), 1, 0},
		{1, array, text, 1, 0x80}, {1, array, text, 2, 3, 'a', 'z', 'k', 2, 0xff, 0xff},
		binary.AppendUvarint([]byte{1, array, text}, math.MaxUint64),
		binary.LittleEndian.AppendUint64([]byte{1, array, byte(core.KindFloat64), 1}, math.Float64bits(math.Inf(1))),
	}
	n := core.TextTableLen()
	for _, wire := range bad {
		d := core.NewFieldDecoder(wire)
		if d.Next() || !errors.Is(d.Err(), core.ErrEncoding) {
			t.Fatal(wire, d.Err())
		}
	}
	if core.TextTableLen() != n {
		t.Fatal("malformed array retained text")
	}
}
