package core_test

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func flagNames(n int) string {
	names := make([]string, n)
	for i := range names {
		names[i] = "bit_" + strconv.Itoa(i)
	}
	return strings.Join(names, "|")
}

func semanticSchema() core.ComponentSchema {
	return core.ComponentSchema{ID: 2, Name: "test.fixture", Version: 1, Fields: []core.FieldSchema{
		{ID: 1, Name: "state", Class: core.Authored, Kind: core.KindUint, Enum: "off|on|stand_by"},
		{ID: 2, Name: "layers", Class: core.Authored, Kind: core.KindUint, Flags: "solid|trigger|water"},
		{ID: 3, Name: "mesh", Class: core.Authored, Kind: core.KindUUID, Reference: "asset:mesh"},
		{ID: 4, Name: "target", Class: core.Authored, Kind: core.KindUUID, Reference: "entity"},
		{ID: 5, Name: "albedo", Class: core.Authored, Kind: core.KindVec3, Colour: true},
		{ID: 6, Name: "clear", Class: core.Authored, Kind: core.KindVec4, Colour: true},
		{ID: 7, Name: "wide", Class: core.Authored, Kind: core.KindUint, Flags: flagNames(64)},
		{ID: 8, Name: "limited", Class: core.Authored, Kind: core.KindUint, Flags: "a|b|c", HasMax: true, Max: 5},
	}}
}

func TestSchemaSemanticValidation(t *testing.T) {
	for _, f := range []core.FieldSchema{
		{Kind: core.KindText, Reference: "entity"},
		{Kind: core.KindUUID, Reference: "mesh"},
		{Kind: core.KindUUID, Reference: "asset:"},
		{Kind: core.KindUUID, Reference: "asset:mesh:extra"},
		{Kind: core.KindInt, Enum: "closed|open"},
		{Kind: core.KindBool, Flags: "enabled"},
		{Kind: core.KindUint, Enum: "on", Flags: "off"},
		{Kind: core.KindUint, Enum: "red||blue"},
		{Kind: core.KindUint, Enum: "red|blue|red"},
		{Kind: core.KindUint, Flags: "one|"},
		{Kind: core.KindUint, Flags: "one|badName"},
		{Kind: core.KindUint, Flags: "one|2"},
		{Kind: core.KindUint, Flags: "one|bad__name"},
		{Kind: core.KindUint, Flags: "one|name_"},
		{Kind: core.KindUint, Flags: "one|two|one"},
		{Kind: core.KindUint, Flags: flagNames(65)},
		{Kind: core.KindVec2, Colour: true},
		{Kind: core.KindQuat, Colour: true},
	} {
		var r core.SchemaRegistry
		s := semanticSchema()
		f.ID, f.Name, f.Class = 1, "state", core.Authored
		s.Fields[0] = f
		if err := r.Register(s); !errors.Is(err, core.ErrSchema) || r.Len() != 0 {
			t.Fatalf("invalid semantics %+v: %v", f, err)
		}
	}
}

func TestSchemaSemanticCommands(t *testing.T) {
	s := semanticSchema()
	st := newStore(entA)
	_, w := worldApp(t, core.WorldEdit, st, func(a *core.App) error { return a.Schemas().Register(s) })
	set := func(id core.FieldID, n uint64) core.Command {
		return core.SetField(entA, s.ID, id, core.UintValue(n))
	}
	for _, cmd := range []core.Command{set(1, 0), set(2, 0), set(7, 0), set(8, 0)} {
		st.fields[cmd.Field] = cmd.Value
	}
	before, revs := st.snapshot()
	for _, bad := range []core.Command{set(1, 3), set(1, math.MaxUint64), set(2, 8), set(2, 1<<63), set(8, 6)} {
		f, _ := s.Field(bad.Field.Field)
		if f.ValidateValue(bad.Value) == nil {
			t.Fatal("validation accepted", bad)
		}
		batch := core.Batch{Author: agent, Commands: []core.Command{set(1, 1), bad}}
		if id, err := w.Commands().Apply(&batch); id != 0 || core.CodeOf(err) != core.CodeInvalid || !st.equal(before, revs) {
			t.Fatal("invalid command reached mutation", bad, id, err)
		}
	}
	batch := core.Batch{Author: agent, Commands: []core.Command{set(1, 2), set(2, 7), set(7, math.MaxUint64), set(8, 5)}}
	if n := testing.AllocsPerRun(100, func() {
		if _, err := w.Commands().Apply(&batch); err != nil {
			panic(err)
		}
	}); n != 0 {
		t.Fatalf("valid commands allocated %g times", n)
	}
	for _, cmd := range batch.Commands {
		if got := st.fields[cmd.Field]; got != cmd.Value {
			t.Fatal("stored", got, "want", cmd.Value)
		}
	}
	// A float64 comparison cannot distinguish these adjacent 63-bit values.
	flags := core.FieldSchema{Kind: core.KindUint, Flags: flagNames(63)}
	if flags.ValidateValue(core.UintValue(1<<63-1)) != nil || flags.ValidateValue(core.UintValue(1<<63)) == nil {
		t.Fatal("lost precision at bit 63")
	}
}

func TestSchemaSemanticExport(t *testing.T) {
	s, plain := semanticSchema(), semanticSchema()
	for i := range plain.Fields {
		f := &plain.Fields[i]
		f.Enum, f.Flags, f.Reference, f.Colour = "", "", "", false
	}
	var reg, base core.SchemaRegistry
	if err := reg.Register(s); err != nil {
		t.Fatal(err)
	}
	if err := base.Register(plain); err != nil {
		t.Fatal(err)
	}
	if s.Fingerprint() != plain.Fingerprint() || reg.Hash() != base.Hash() {
		t.Fatal("metadata changed the persisted layout")
	}
	b, err := reg.ExportJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	type property struct {
		Enum      []int       `json:"enum"`
		Maximum   json.Number `json:"maximum"`
		Names     []string    `json:"x-god3-enum"`
		Bits      []string    `json:"x-god3-flags"`
		Reference string      `json:"x-god3-reference"`
		Colour    bool        `json:"x-god3-colour"`
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]property `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	p := doc.Defs[s.Name].Properties
	if !slices.Equal(p["state"].Enum, []int{0, 1, 2}) || !slices.Equal(p["state"].Names, []string{"off", "on", "stand_by"}) ||
		!slices.Equal(p["layers"].Bits, []string{"solid", "trigger", "water"}) || p["layers"].Maximum != "7" ||
		p["wide"].Maximum != "18446744073709551615" || p["limited"].Maximum != "5" ||
		p["mesh"].Reference != "asset:mesh" || p["target"].Reference != "entity" || !p["albedo"].Colour || !p["clear"].Colour {
		t.Fatal("missing field semantics", p)
	}
}
