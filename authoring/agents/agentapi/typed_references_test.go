//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

type linkSchema struct{ core.BasePlugin }

func (linkSchema) ID() string { return "test.links" }
func (linkSchema) Build(app *core.App) error {
	return app.Schemas().Register(core.ComponentSchema{
		ID: 104, Name: "test.links", Version: 1,
		Fields: []core.FieldSchema{
			{ID: 1, Name: "mesh", Kind: core.KindUUID, Class: core.Authored, Reference: "asset:mesh"},
			{ID: 2, Name: "target", Kind: core.KindUUID, Class: core.Authored, Reference: "entity"},
		},
	})
}

func TestBatchTypedReferences(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, linkSchema{})
	c := h.session("a", tokenA)
	const world = "edit:links"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: world}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: world, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1)},
	}}, nil)

	// A forward reference, a link to an earlier spawn and an existing entity.
	// All three must be rejected as mesh IDs during the same preflight.
	prm := agent.BatchParams{World: world, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(2), Components: map[string]map[string]json.RawMessage{
			"test.links": {"mesh": raw(id(4)), "target": raw(id(4))},
		}},
		{Op: agent.OpSpawn, Entity: id(3)},
		{Op: agent.OpAdd, Entity: id(3), Component: "test.links", Values: map[string]json.RawMessage{"mesh": raw(id(2))}},
		{Op: agent.OpSet, Entity: id(3), Component: "test.links", Field: "mesh", Value: raw(id(1))},
		{Op: agent.OpSpawn, Entity: id(4)},
	}}
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		resp := c.fail(agent.MethodCmdBatch, prm, core.CodeInvalid)
		details := resp.Data.Details
		if len(details) != 3 {
			t.Fatalf("dry=%t: expected three bad references, got %v", dry, details)
		}
		for i, index := range []string{"command 0:", "command 2:", "command 3:"} {
			if !strings.HasPrefix(details[i], index) || !strings.Contains(details[i], "requires asset:mesh, got entity") {
				t.Fatal(details[i])
			}
		}
		var rev agent.WorldResult
		c.ok(agent.MethodWorldRevision, agent.WorldParams{World: world}, &rev)
		if rev.World.Entities != 1 || rev.World.Revision != 1 {
			t.Fatal("rejected references changed the world", rev.World)
		}
	}

	// Keep unresolved IDs for repair, and allow an empty asset slot.
	prm.Commands[0].Components["test.links"]["mesh"] = raw(id(99))
	prm.Commands[2].Values["mesh"] = raw(uuid.UUID{})
	prm.Commands[3].Value = raw(id(98))
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		c.ok(agent.MethodCmdBatch, prm, nil)
	}
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: world, Components: []string{"test.links"}}, &tree)
	if len(tree.Entities) != 4 {
		t.Fatal("wrong tree after retry", tree.Total)
	}
	a, b := tree.Entities[1].Values["test.links"], tree.Entities[2].Values["test.links"]
	if string(a["mesh"]) != string(raw(id(99))) || string(a["target"]) != string(raw(id(4))) || string(b["mesh"]) != string(raw(id(98))) {
		t.Fatal("lost unresolved asset or forward entity link", a, b)
	}
}
