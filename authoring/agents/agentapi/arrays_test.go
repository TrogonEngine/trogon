//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

type arraySchema struct{ core.BasePlugin }

func (arraySchema) ID() string { return "test.arrays" }
func (arraySchema) Build(app *core.App) error {
	return app.Schemas().Register(core.ComponentSchema{
		ID: 105, Name: "test.arrays", Version: 1,
		Fields: []core.FieldSchema{
			{ID: 1, Name: "values", Kind: core.KindArray, Class: core.Authored, Element: core.KindUint, MaxItems: 2},
			{ID: 2, Name: "labels", Kind: core.KindArray, Class: core.Authored, Element: core.KindText, MaxItems: 2},
			{ID: 3, Name: "points", Kind: core.KindArray, Class: core.Authored, Element: core.KindVec3, MaxItems: 2},
			{ID: 4, Name: "meshes", Kind: core.KindArray, Class: core.Authored, Element: core.KindUUID, Reference: "asset:mesh", MaxItems: 2},
			{ID: 5, Name: "targets", Kind: core.KindArray, Class: core.Authored, Element: core.KindUUID, Reference: "entity", MaxItems: 2},
			{ID: 6, Name: "states", Kind: core.KindArray, Class: core.Authored, Element: core.KindUint, Enum: "off|on", MaxItems: 2},
			{ID: 7, Name: "layers", Kind: core.KindArray, Class: core.Authored, Element: core.KindUint, Flags: "near|far", MaxItems: 2},
		},
	})
}

func TestArrayBatch(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, arraySchema{})
	c := h.session("a", tokenA)
	const world = "edit:array"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: world}, nil)

	var schema agent.SchemaResult
	c.ok(agent.MethodSchemaComponents, struct{}{}, &schema)
	type property struct {
		Type     string
		MaxItems int
		Items    struct {
			Reference string `json:"x-god3-reference"`
		}
	}
	var doc struct {
		Defs map[string]struct{ Properties map[string]property } `json:"$defs"`
	}
	if err := json.Unmarshal(schema.Schema, &doc); err != nil {
		t.Fatal(err)
	}
	prop := doc.Defs["test.arrays"].Properties["meshes"]
	if prop.Type != "array" || prop.MaxItems != 2 || prop.Items.Reference != "asset:mesh" {
		t.Fatal(prop)
	}

	values := map[string]json.RawMessage{
		"values":  raw([]uint64{1<<53 + 1, math.MaxUint64}),
		"points":  raw([][3]float32{{1, 2, -3}, {-0.25, 0, 1}}),
		"labels":  raw([]string{"primeiro <&>\n", "sétimo"}),
		"meshes":  raw([]uuid.UUID{id(42), {}}), // unknown IDs remain repairable
		"targets": raw([]uuid.UUID{id(2), id(1)}),
		"states":  raw([]int{0, 1}),
		"layers":  raw([]int{}),
	}
	prm := agent.BatchParams{World: world, DryRun: true, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Components: map[string]map[string]json.RawMessage{"test.arrays": values}},
		{Op: agent.OpSpawn, Entity: id(2)},
	}}
	na, nt := core.ArrayTableLen(), core.TextTableLen()
	var preview agent.BatchResult
	c.ok(agent.MethodCmdBatch, prm, &preview)
	if !preview.DryRun || preview.Applied || preview.Fields != len(values) {
		t.Fatal(preview)
	}
	seen := map[string]bool{}
	for _, ch := range preview.Diff {
		if ch.Op != agent.OpSet {
			continue
		}
		if string(ch.Before) != "[]" || string(ch.After) != string(values[ch.Field]) {
			t.Fatalf("%s: %s -> %s, want %s", ch.Field, ch.Before, ch.After, values[ch.Field])
		}
		seen[ch.Field] = true
	}
	if len(seen) != len(values) {
		t.Fatal("missing fields", seen)
	}
	if core.ArrayTableLen() != na || core.TextTableLen() != nt {
		t.Fatal("preview interned arrays or strings")
	}

	prm.DryRun = false
	c.ok(agent.MethodCmdBatch, prm, nil)
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: world, Components: []string{"test.arrays"}}, &tree)
	for name, want := range values {
		if got := tree.Entities[0].Values["test.arrays"][name]; string(got) != string(want) {
			t.Errorf("%s: %s want %s", name, got, want)
		}
	}
}

func TestArrayBatchRejectsBeforeWrites(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, arraySchema{})
	c := h.session("a", tokenA)
	const world = "edit:array_errors"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: world}, nil)
	wrong := raw([]uuid.UUID{id(42), id(2)})
	prm := agent.BatchParams{World: world, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Components: map[string]map[string]json.RawMessage{"test.arrays": {
			"meshes": wrong, "labels": raw([]string{"rejected array label"}), "states": raw([]int{1, 2}),
		}}},
		{Op: agent.OpSpawn, Entity: id(2)},
		{Op: agent.OpAdd, Entity: id(2), Component: "test.arrays", Values: map[string]json.RawMessage{"meshes": wrong}},
		{Op: agent.OpSet, Entity: id(1), Component: "test.arrays", Field: "meshes", Value: wrong},
	}}
	for _, tc := range []struct{ field, value string }{
		{"layers", "[3,4]"},
		{"values", "[1,2,3]"},
		{"values", "null"},
		{"values", "[null]"},
		{"values", "[0,\"1\"]"},
		{"points", "[[0,null,2]]"},
		{"labels", "[null]"},
		{"labels", string(raw([]string{strings.Repeat("á", 129)}))},
	} {
		prm.Commands = append(prm.Commands, agent.BatchCommand{Op: agent.OpSet, Entity: id(1), Component: "test.arrays", Field: tc.field, Value: json.RawMessage(tc.value)})
	}
	na, nt := core.ArrayTableLen(), core.TextTableLen()
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		got := c.fail(agent.MethodCmdBatch, prm, core.CodeInvalid).Data.Details
		if len(got) != len(prm.Commands) || strings.Count(strings.Join(got, "\n"), "meshes[1] requires asset:mesh, got entity") != 3 {
			t.Fatalf("dry=%t errors %v", dry, got)
		}
		var rev agent.WorldResult
		c.ok(agent.MethodWorldRevision, agent.WorldParams{World: world}, &rev)
		if rev.World.Entities != 0 || rev.World.Revision != 0 {
			t.Fatal(rev.World)
		}
	}
	// The references and schemas are valid but a later set targets a missing entity.
	prm.Commands = []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Components: map[string]map[string]json.RawMessage{"test.arrays": {"labels": raw([]string{"rolled back label"})}}},
		{Op: agent.OpSet, Entity: id(3), Component: "test.arrays", Field: "values", Value: raw([]int{9})},
	}
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		c.fail(agent.MethodCmdBatch, prm, core.CodeNotFound)
	}
	if core.ArrayTableLen() != na || core.TextTableLen() != nt {
		t.Fatal("rejected batch retained array input")
	}
}

func TestArrayPredicate(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, arraySchema{})
	c := h.session("a", tokenA)
	const w = "ws:arrays"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1)},
		{Op: agent.OpAdd, Entity: id(1), Component: "test.arrays", Values: map[string]json.RawMessage{"values": raw([]uint64{1<<53 + 1})}},
		{Op: agent.OpSet, Entity: id(1), Component: "test.arrays", Field: "labels", Value: raw([]string{"A"})},
	}}, nil)
	na, nt := core.ArrayTableLen(), core.TextTableLen()
	var q agent.QueryResult
	c.ok(agent.MethodSimQuery, agent.QueryParams{World: w, Where: &agent.Predicate{All: []agent.Predicate{
		{Op: agent.PredEq, Entity: id(1), Component: "test.arrays", Field: "values", Value: raw([]uint64{1<<53 + 1})},
		{Op: agent.PredNe, Entity: id(1), Component: "test.arrays", Field: "values", Value: raw([]uint64{1 << 53})},
		{Op: agent.PredNe, Entity: id(1), Component: "test.arrays", Field: "labels", Value: raw([]string{"not interned by query"})},
	}}}, &q)
	if q.Holds == nil || !*q.Holds {
		t.Fatal(q)
	}
	if core.ArrayTableLen() != na || core.TextTableLen() != nt {
		t.Fatal("query retained input")
	}
}
