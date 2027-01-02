package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/placement"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Only expose named tools from the project the bridge operator enabled.
// The remote request cannot supply code, paths or another project.
func (b *bridge) placementNames(ms []agent.MethodInfo) []string {
	if b.placements == "" || b.eng.conn == nil || b.eng.methods == nil || !listed(ms, agent.MethodCmdBatch) || listed(ms, "cmd.placement") {
		return nil
	}
	names, _ := placement.List(b.placements)
	return names
}

func (b *bridge) addPlacements(list []tool, ms []agent.MethodInfo) {
	names := b.placementNames(ms)
	if len(names) == 0 {
		return
	}
	for i := range list {
		t := &list[i]
		if t.Name != "cmd" {
			continue
		}
		t.Description += "\nplacement: Dry-run a trusted Go placement tool with optional inputs. Set describe to list fields and defaults. Both run the tool with the bridge user’s permissions. A preview returns a separate cmd.batch request for review. (world, placement, inputs?, describe?)"
		props := t.InputSchema["properties"].(map[string]any)
		op := props["op"].(map[string]any)
		op["enum"] = append(op["enum"].([]string), "placement")
		props["placement"] = map[string]any{"type": "string", "enum": names}
		props["inputs"] = map[string]any{"type": "object", "maxProperties": 64, "additionalProperties": map[string]any{"type": []string{"number", "boolean", "string"}}}
		props["describe"] = map[string]any{"type": "boolean"}
	}
}

func (b *bridge) placementPreview(ms []agent.MethodInfo, args map[string]json.RawMessage) (*toolResult, *rpcError) {
	var target, name string
	for key := range args {
		switch key {
		case "world", "placement", "inputs", "describe":
		default:
			return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Unknown placement argument"}
		}
	}
	if json.Unmarshal(args["world"], &target) != nil || strings.TrimSpace(target) == "" || json.Unmarshal(args["placement"], &name) != nil || !slices.Contains(b.placementNames(ms), name) {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Supply a world and a listed placement tool"}
	}
	var values placement.Inputs
	if raw, ok := args["inputs"]; ok {
		v, err := placement.ParseInputs(raw)
		if err != nil {
			return nil, &rpcError{Code: agent.CodeInvalidParams, Message: err.Error()}
		}
		values = v
	}
	var describe bool
	if raw, ok := args["describe"]; ok && (string(raw) == "null" || json.Unmarshal(raw, &describe) != nil) {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Expected a boolean for describe"}
	}
	p, err := placement.InProjectWithInputs(context.Background(), b.placements, name, values)
	if err != nil {
		return errorResult(core.CodeInvalid, err.Error(), 0, nil), nil
	}
	if describe {
		data, _ := json.Marshal(map[string]any{"placement": name, "inputs": p.Parameters})
		return &toolResult{Content: []content{{Type: "text", Text: string(data)}}}, nil
	}
	return b.validateRecipe(p.Batch(target)), nil
}
