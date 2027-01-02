package core

import (
	"errors"
	"testing"
)

func TestArrayRetention(t *testing.T) {
	// Use a private table so this test cannot exhaust the process quota.
	table := arrayTable{total: maxArrayValues - 1}
	input := []Value{BoolValue(false)}
	first, err := table.intern(KindBool, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = table.intern(KindBool, []Value{BoolValue(true)}); !errors.Is(err, ErrArray) || CodeOf(err) != CodeQuota {
		t.Fatal("quota", err)
	}
	if a, err := table.intern(KindBool, input); err != nil || a != first {
		t.Fatal("duplicate when full", err)
	}
	before := TextTableLen()
	if _, err := table.internText(make([]Value, 1), func(int) string { return "not retained after quota" }); CodeOf(err) != CodeQuota || TextTableLen() != before {
		t.Fatal("quota retained text", err)
	}
	table.entries = make([]arrayEntry, maxArrays)
	if a, err := table.intern(KindText, nil); err != nil || a.Len() != 0 || a.Element() != KindText || len(table.entries) != maxArrays {
		t.Fatal("empty defaults must remain available", err)
	}
}

func TestMaxEncodedBytes(t *testing.T) {
	for _, scalar := range []Value{BoolValue(true), IntValue(-2), Float32Value(0.5), Vec3Value([3]float32{}), QuatValue([4]float32{}), TextValue(MustText(string(make([]byte, MaxTextLen))))} {
		items := make([]Value, 128)
		for i := range items {
			items[i] = scalar
		}
		a, err := NewArray(scalar.Kind(), items)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []Value{scalar, ArrayValue(a)} {
			f := FieldSchema{ID: 300, Kind: v.Kind()}
			if v.Kind() == KindArray {
				f.Element, f.MaxItems = scalar.Kind(), uint32(len(items))
			}
			if n := len(AppendField(nil, f.ID, v)); n != f.MaxEncodedBytes() {
				t.Fatalf("%v length %d vs limit %d", v.Kind(), n, f.MaxEncodedBytes())
			}
		}
	}
}

func TestNewTextArray(t *testing.T) {
	n := TextTableLen()
	for _, end := range []string{string([]byte{255}), string(make([]byte, MaxTextLen+1))} {
		if _, err := NewTextArray([]string{"do not intern the first string", end}); CodeOf(err) != CodeInvalid || TextTableLen() != n {
			t.Fatal("retained invalid text array", err)
		}
	}
	a, err := NewTextArray([]string{"água", ""})
	if err != nil || a.Element() != KindText || a.Len() != 2 || a.At(0).Text().String() != "água" || a.At(1).Text() != 0 {
		t.Fatal("text array", err)
	}
}

func TestSchemaFieldDecoder(t *testing.T) {
	beforeArrays, beforeText := ArrayTableLen(), TextTableLen()
	f := FieldSchema{ID: 1, Kind: KindArray, Element: KindUint, MaxItems: 1, Enum: "closed|open"}
	schema := ComponentSchema{Fields: []FieldSchema{f}}
	var bad []byte
	bad = append(bad, 1, byte(KindArray), byte(KindUint), 1)
	bad = appendScalar(bad, UintValue(127044165))
	label := "schema decoder should reject this new string"
	wrong := append([]byte{1, byte(KindArray), byte(KindText), 1, byte(len(label))}, label...)
	for _, wire := range [][]byte{bad, wrong, append([]byte{1, byte(KindText), byte(len(label))}, label...)} {
		d := NewSchemaFieldDecoder(wire, &schema)
		if d.Next() || !errors.Is(d.Err(), ErrEncoding) || ArrayTableLen() != beforeArrays || TextTableLen() != beforeText {
			t.Fatal("invalid array retained", d.Err())
		}
	}
	a, err := NewArray(KindUint, []Value{UintValue(1)})
	if err != nil {
		t.Fatal(err)
	}
	d := NewSchemaFieldDecoder(AppendField(nil, 1, ArrayValue(a)), &schema)
	if !d.Next() || d.Value() != ArrayValue(a) || d.Next() || d.Err() != nil {
		t.Fatal(d.Err())
	}
}
