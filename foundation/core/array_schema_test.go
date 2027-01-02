package core_test

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

func arraySchema() core.ComponentSchema {
	return core.ComponentSchema{ID: 2, Name: "test.controls", Version: 1, Fields: []core.FieldSchema{
		{ID: 1, Name: "states", Class: core.Authored, Kind: core.KindArray, Element: core.KindUint, MaxItems: 2, Enum: "off|on"},
		{ID: 2, Name: "meshes", Class: core.Authored, Kind: core.KindArray, Element: core.KindUUID, MaxItems: 3, Reference: "asset:mesh"},
		{ID: 3, Name: "colours", Class: core.Authored, Kind: core.KindArray, Element: core.KindVec3, MaxItems: 4, Colour: true, HasMin: true, Min: 0},
		{ID: 4, Name: "layers", Class: core.Authored, Kind: core.KindArray, Element: core.KindUint, MaxItems: 3, Flags: "near|far"},
	}}
}

func TestArraySchema(t *testing.T) {
	for _, f := range []core.FieldSchema{
		{Kind: core.KindInt, Element: core.KindInt},
		{Kind: core.KindUint, MaxItems: 4},
		{Kind: core.KindArray, MaxItems: 1},
		{Kind: core.KindArray, Element: core.KindArray, MaxItems: 2},
		{Kind: core.KindArray, Element: core.KindUint},
		{Kind: core.KindArray, Element: core.KindUint, MaxItems: core.MaxArrayLen + 1},
		{Kind: core.KindArray, Element: core.KindBool, MaxItems: 1, HasMax: true},
		{Kind: core.KindArray, Element: core.KindUUID, MaxItems: 2, Enum: "invalid"},
	} {
		s := arraySchema()
		f.ID, f.Name, f.Class = 1, "test", core.Authored
		s.Fields[0] = f
		var r core.SchemaRegistry
		if !errors.Is(r.Register(s), core.ErrSchema) {
			t.Fatal("accepted", f)
		}
	}
	s := arraySchema()
	var r core.SchemaRegistry
	if err := r.Register(s); err != nil {
		t.Fatal(err)
	}
	for _, f := range s.Fields {
		item := f.ElementSchema()
		f.Kind, f.Element, f.MaxItems = f.Element, 0, 0
		if item != f {
			t.Fatal("lost element metadata", item)
		}
	}
	for _, field := range []core.FieldSchema{
		{Kind: core.KindArray, Element: core.KindInt, MaxItems: 2},
		{Kind: core.KindArray, Element: core.KindUint, MaxItems: 3},
	} {
		other := arraySchema()
		other.Fields[0].Element, other.Fields[0].MaxItems = field.Element, field.MaxItems
		if s.Fingerprint() == other.Fingerprint() {
			t.Fatal("array layout alias", field)
		}
	}
	b, err := r.ExportJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	type item struct {
		Kind      string `json:"x-god3-kind"`
		Reference string `json:"x-god3-reference"`
		Colour    bool   `json:"x-god3-colour"`
		Enum      []int  `json:"enum"`
		MaxItems  int    `json:"maxItems"`
		Maximum   int    `json:"maximum"`
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Type     string `json:"type"`
				Items    item   `json:"items"`
				MaxItems int    `json:"maxItems"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	p := doc.Defs[s.Name].Properties
	if p["states"].Type != "array" || p["states"].MaxItems != 2 || p["states"].Items.Kind != "uint" || !slices.Equal(p["states"].Items.Enum, []int{0, 1}) ||
		p["meshes"].Items.Reference != "asset:mesh" || p["layers"].Items.Maximum != 3 || !p["colours"].Items.Colour || p["colours"].Items.MaxItems != 3 {
		t.Fatal("incomplete item schema", string(b))
	}
}

func TestArrayValidationDoesNotRetain(t *testing.T) {
	field := arraySchema().Fields[0]
	n := core.ArrayTableLen()
	for i := range 200 {
		err := field.ValidateArray([]core.Value{core.UintValue(uint64(i))})
		if (err == nil) != (i < 2) {
			t.Fatal(i, err)
		}
	}
	if core.ArrayTableLen() != n {
		t.Fatal("validating a candidate retained an array")
	}
}

func TestArrayIntegerRange(t *testing.T) {
	const edge = 1 << 53
	for _, tc := range []struct {
		kind       core.ValueKind
		valid, bad core.Value
		min, max   float64
	}{
		{core.KindUint, core.UintValue(edge), core.UintValue(edge + 1), 0, edge},
		{core.KindInt, core.IntValue(-edge), core.IntValue(-edge - 1), -edge, 0},
		{core.KindInt, core.IntValue(2), core.IntValue(1), 1.5, 2.5},
		{core.KindUint, core.UintValue(math.MaxUint64), core.UintValue(0), 1, 0x1p64},
		{core.KindInt, core.IntValue(math.MinInt64), core.IntValue(-1), -0x1p63, -2},
	} {
		f := core.FieldSchema{Kind: core.KindArray, Element: tc.kind, MaxItems: 1, HasMin: true, Min: tc.min, HasMax: true, Max: tc.max}
		if err := f.ValidateArray([]core.Value{tc.valid}); err != nil {
			t.Fatal(tc.valid, err)
		}
		if err := f.ValidateArray([]core.Value{tc.bad}); err == nil {
			t.Fatal(tc.bad)
		}
	}
}

type arrayStore struct{ *store }

func (a arrayStore) ReferenceKind(id uuid.UUID) string {
	if id == entA {
		return "entity"
	}
	if id == entB {
		return "asset:mesh"
	}
	return ""
}

func TestArrayCommands(t *testing.T) {
	s := arraySchema()
	st := newStore(entA)
	_, w := worldApp(t, core.WorldEdit, st, func(a *core.App) error { return a.Schemas().Register(s) })
	w.Commands().SetTarget(arrayStore{st})
	set := func(i int, values ...core.Value) core.Command {
		field := s.Fields[i]
		return core.SetField(entA, s.ID, field.ID, arrayOf(t, field.Element, values...))
	}
	for i := range s.Fields {
		cmd := set(i)
		st.fields[cmd.Field] = cmd.Value
	}
	initial, revs := st.snapshot()
	good := set(0, core.UintValue(1))
	for _, bad := range []core.Command{
		set(0, core.UintValue(0), core.UintValue(0), core.UintValue(0)),
		set(0, core.UintValue(2)),
		set(1, core.UUIDValue(entB), core.UUIDValue(entA)),
		set(2, core.Vec3Value([3]float32{1, -1, 2})),
		set(3, core.UintValue(4)),
		core.SetField(entA, s.ID, 1, arrayOf(t, core.KindBool)),
		core.SetField(entA, s.ID, 1, core.ArrayValue(core.Array{})),
	} {
		batch := core.Batch{Author: agent, Commands: []core.Command{good, bad}}
		bid, err := w.Commands().Apply(&batch)
		if bid != 0 || core.CodeOf(err) != core.CodeInvalid || !st.equal(initial, revs) {
			t.Fatal("mutated", bad, err)
		}
		if bad.Field.Field == 2 && !strings.Contains(err.Error(), "meshes[1]") {
			t.Fatal("reference position missing", err)
		}
	}
	batch := core.Batch{Author: agent, Commands: []core.Command{good, set(1, core.UUIDValue(entB), core.UUIDValue(entX))}}
	if n := testing.AllocsPerRun(100, func() {
		if _, err := w.Commands().Apply(&batch); err != nil {
			panic(err)
		}
	}); n != 0 {
		t.Fatal("command allocations", n)
	}
}
