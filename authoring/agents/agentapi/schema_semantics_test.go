//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type switchSchema struct{ core.BasePlugin }

func (switchSchema) ID() string { return "test.switch" }
func (switchSchema) Build(app *core.App) error {
	// No min/max bounds. The names alone constrain the stored integers.
	return app.Schemas().Register(core.ComponentSchema{
		ID: 103, Name: "test.switch", Version: 1,
		Fields: []core.FieldSchema{
			{ID: 1, Name: "state", Kind: core.KindUint, Class: core.Authored, Enum: "off|on"},
			{ID: 2, Name: "layers", Kind: core.KindUint, Class: core.Authored, Flags: "near|far"},
		},
	})
}

func TestComponentSchemaSemantics(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, switchSchema{})
	c := h.session("a", tokenA)
	var result agent.SchemaResult
	c.ok(agent.MethodSchemaComponents, struct{}{}, &result)
	type property struct {
		Enum    []int    `json:"enum"`
		Names   []string `json:"x-god3-enum"`
		Flags   []string `json:"x-god3-flags"`
		Maximum int      `json:"maximum"`
	}
	var schema struct {
		Defs map[string]struct {
			Properties map[string]property `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(result.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	fields := schema.Defs["test.switch"].Properties
	state, layers := fields["state"], fields["layers"]
	if !slices.Equal(state.Enum, []int{0, 1}) || !slices.Equal(state.Names, []string{"off", "on"}) ||
		!slices.Equal(layers.Flags, []string{"near", "far"}) || layers.Maximum != 3 {
		t.Fatal("agent schema does not describe the accepted values", fields)
	}
}

func TestBatchSchemaSemantics(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, switchSchema{})
	c := h.session("a", tokenA)
	const world = "edit:switch"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: world}, nil)
	prm := agent.BatchParams{World: world, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Components: map[string]map[string]json.RawMessage{
			"test.switch": {"layers": raw(4)},
		}},
		{Op: agent.OpSet, Entity: id(1), Component: "test.switch", Field: "state", Value: raw(2)},
	}}
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		resp := c.fail(agent.MethodCmdBatch, prm, core.CodeInvalid)
		details := resp.Data.Details
		if len(details) != 2 || !strings.Contains(details[0], "layers") || !strings.Contains(details[1], "state") {
			t.Fatalf("dry=%t: expected both invalid fields, got %v", dry, details)
		}
		var rev agent.WorldResult
		c.ok(agent.MethodWorldRevision, agent.WorldParams{World: world}, &rev)
		if rev.World.Entities != 0 || rev.World.Revision != 0 {
			t.Fatal("invalid batch changed the world", rev.World)
		}
	}

	prm.Commands[0].Components["test.switch"]["layers"] = raw(3)
	prm.Commands[1].Value = raw(1)
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		var result agent.BatchResult
		c.ok(agent.MethodCmdBatch, prm, &result)
		if result.DryRun != dry || result.Applied == dry || result.Fields != 2 {
			t.Fatal("unexpected valid batch", result)
		}
	}
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: world, Components: []string{"test.switch"}}, &tree)
	if len(tree.Entities) != 1 {
		t.Fatal("expected one committed entity", tree.Total)
	}
	fields := tree.Entities[0].Values["test.switch"]
	if string(fields["layers"]) != "3" || string(fields["state"]) != "1" {
		t.Fatal("wrong values after retry", fields)
	}
}

// TestDryRunKnowsIntegerWidth: a dry run refuses a number that the component's
// Go field cannot hold, as the batch itself does.
func TestDryRunKnowsIntegerWidth(t *testing.T) {
	c := newHarness(t, agentapi.Config{}, store.NewPlugin()).session("a", tokenA)
	const world = "edit:width"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: world}, nil)
	spawn := func(label int) agent.BatchParams {
		return agent.BatchParams{World: world, DryRun: true, Commands: []agent.BatchCommand{
			{Op: agent.OpSpawn, Entity: id(1), Components: map[string]map[string]json.RawMessage{"world.editor_info": {"label": raw(label)}}},
		}}
	}
	c.ok(agent.MethodCmdBatch, spawn(255), nil)
	prm := spawn(256) // a uint8
	c.fail(agent.MethodCmdBatch, prm, core.CodeInvalid)
	prm.DryRun = false
	c.fail(agent.MethodCmdBatch, prm, core.CodeInvalid)
}
