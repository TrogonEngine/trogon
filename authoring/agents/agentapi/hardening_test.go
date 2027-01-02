//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// jsonNames returns the JSON names of a struct type's fields.
func jsonNames(t reflect.Type) []string {
	var out []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// TestSchemaCommands: schema.commands serves a JSON Schema that matches
// the wire types: the parameters are BatchParams' fields, there is one
// definition per op, each op takes only BatchCommand fields, and every
// BatchCommand field is taken by some op (a field added to the type and
// forgotten in the schema fails here).
func TestSchemaCommands(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	var res agent.SchemaResult
	c.ok(agent.MethodSchemaCommands, struct{}{}, &res)
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Defs       map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(res.Schema, &s); err != nil {
		t.Fatalf("schema.commands is not JSON: %v", err)
	}
	keys := func(m map[string]json.RawMessage) []string {
		return slices.Sorted(func(yield func(string) bool) {
			for k := range m {
				if !yield(k) {
					return
				}
			}
		})
	}
	if got, want := keys(s.Properties), jsonNames(reflect.TypeFor[agent.BatchParams]()); !slices.Equal(got, want) {
		t.Errorf("parameters %q, BatchParams has %q", got, want)
	}
	cmdFields := jsonNames(reflect.TypeFor[agent.BatchCommand]())
	used := map[string]bool{}
	for _, op := range []string{agent.OpSpawn, agent.OpInstance, agent.OpDespawn, agent.OpSet, agent.OpAdd, agent.OpRemove, agent.OpReparent} {
		d, ok := s.Defs[op]
		if !ok {
			t.Errorf("no definition for op %q", op)
			continue
		}
		if !slices.Contains(d.Required, "op") || !slices.Contains(d.Required, "entity") {
			t.Errorf("op %q does not require op and entity: %q", op, d.Required)
		}
		for _, k := range keys(d.Properties) {
			if !slices.Contains(cmdFields, k) {
				t.Errorf("op %q takes %q, which BatchCommand does not have", op, k)
			}
			used[k] = true
		}
	}
	for _, f := range cmdFields {
		if !used[f] {
			t.Errorf("BatchCommand field %q is in no op of schema.commands", f)
		}
	}
}

// TestPIEBatchIsEphemeral: a batch sent to "pie" applies and is answered
// ephemeral (it disappears on Stop); one sent to a workspace is not.
func TestPIEBatchIsEphemeral(t *testing.T) {
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxPlayWorlds: 2}})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "pie"}, nil)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:w"}, nil)
	var pie, ws agent.BatchResult
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "pie", Commands: room()}, &pie)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "ws:w", Commands: room()}, &ws)
	if !pie.Applied || !pie.Ephemeral || pie.Spawned != len(room()) {
		t.Errorf("pie batch: %+v", pie)
	}
	if !ws.Applied || ws.Ephemeral {
		t.Errorf("workspace batch: %+v", ws)
	}
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: "pie"}, &tree)
	if tree.Total != len(room()) {
		t.Errorf("pie holds %d entities after the batch", tree.Total)
	}
	reader := h.session("reader", tokenR)
	reader.fail(agent.MethodCmdBatch, agent.BatchParams{World: "pie", Commands: room()}, core.CodeDenied)
}
