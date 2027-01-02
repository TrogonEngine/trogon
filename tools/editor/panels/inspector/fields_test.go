package inspector

import (
	"github.com/trogonengine/trogon/foundation/core"
	"math"
	"testing"
)

func TestFieldKinds(t *testing.T) {
	for _, tc := range []struct {
		old  core.Value
		lane int
		text string
		want core.Value
	}{
		{core.BoolValue(false), 0, "true", core.BoolValue(true)},
		{core.IntValue(0), 0, "-9223372036854775808", core.IntValue(math.MinInt64)},
		{core.UintValue(0), 0, "18446744073709551615", core.UintValue(math.MaxUint64)},
		{core.Float32Value(0), 0, "2*1,5", core.Float32Value(3)},
		{core.Float64Value(0), 0, "1.0000000000000002", core.Float64Value(1.0000000000000002)},
		{core.Vec2Value([2]float32{1, 2}), 1, "3", core.Vec2Value([2]float32{1, 3})},
		{core.Vec3Value([3]float32{1, 2, 3}), 1, "9", core.Vec3Value([3]float32{1, 9, 3})},
		{core.Vec4Value([4]float32{1, 2, 3, 4}), 3, ".25", core.Vec4Value([4]float32{1, 2, 3, .25})},
		{core.QuatValue([4]float32{0, 0, 0, -1}), 0, "0", core.QuatValue([4]float32{0, 0, 0, -1})},
		{core.TextValue(0), 0, "給水ポンプ", core.TextValue(core.MustText("給水ポンプ"))},
	} {
		f := Field{Schema: core.FieldSchema{Kind: tc.old.Kind()}, Lane: tc.lane}
		got, err := f.Replace(tc.old, tc.text)
		if err != nil || got != tc.want {
			t.Errorf("%s %v %v", tc.old.Kind(), got, err)
		}
	}
	for _, tc := range []struct {
		old core.Value
		s   string
	}{
		{core.Float32Value(0), "1e40"}, {core.Float64Value(0), "1/0"}, {core.UintValue(0), "-1"}, {core.IntValue(0), "9223372036854775808"},
	} {
		f := Field{Schema: core.FieldSchema{Kind: tc.old.Kind()}}
		if _, err := f.Replace(tc.old, tc.s); err == nil {
			t.Errorf("accepted %q", tc.s)
		}
	}
	// A UUID with no declared reference is typed; a reference is not.
	one := "00000000-0000-0000-0000-000000000001"
	plain := Field{Schema: core.FieldSchema{Kind: core.KindUUID}}
	got, err := plain.Replace(core.UUIDValue([16]byte{}), " "+one+" ")
	if err != nil || got.UUID().String() != one {
		t.Error("plain UUID", got, err)
	}
	if got, err = plain.Replace(got, ""); err != nil || got.UUID() != ([16]byte{}) {
		t.Error("empty UUID", got, err)
	}
	if _, err = plain.Replace(got, "not-a-uuid"); err == nil {
		t.Error("accepted a malformed UUID")
	}
	ref := Field{Schema: core.FieldSchema{Kind: core.KindUUID, Reference: "entity"}}
	if _, err = ref.Replace(got, one); err == nil {
		t.Error("typed an entity reference")
	}
}

func TestFieldOffsets(t *testing.T) {
	for _, tc := range []struct {
		old  core.Value
		step float64
		want core.Value
	}{
		{core.UintValue(math.MaxUint64), -1, core.UintValue(math.MaxUint64 - 1)},
		{core.IntValue(math.MinInt64), 2, core.IntValue(math.MinInt64 + 2)},
		{core.Float64Value(1.5), .25, core.Float64Value(1.75)},
		{core.Vec3Value([3]float32{1, 2, 3}), -.25, core.Vec3Value([3]float32{.75, 2, 3})},
	} {
		f := Field{Schema: core.FieldSchema{Kind: tc.old.Kind()}}
		if got, err := f.Offset(tc.old, tc.step); err != nil || got != tc.want {
			t.Fatal(got, err)
		}
	}
	for _, old := range []core.Value{core.UintValue(math.MaxUint64), core.IntValue(math.MaxInt64), core.BoolValue(true)} {
		f := Field{Schema: core.FieldSchema{Kind: old.Kind()}}
		if _, err := f.Offset(old, 1); err == nil {
			t.Fatal("accepted", old)
		}
	}
}
