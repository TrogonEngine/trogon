package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/editor/placement"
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
		t.Description += "\nplacement: Dry-run a trusted Lua placement tool. Returns a separate cmd.batch request for review. (world, placement)"
		props := t.InputSchema["properties"].(map[string]any)
		op := props["op"].(map[string]any)
		op["enum"] = append(op["enum"].([]string), "placement")
		props["placement"] = map[string]any{"type": "string", "enum": names}
	}
}

func (b *bridge) placementPreview(ms []agent.MethodInfo, args map[string]json.RawMessage) (*toolResult, *rpcError) {
	var target, name string
	if len(args) != 2 || json.Unmarshal(args["world"], &target) != nil || strings.TrimSpace(target) == "" || json.Unmarshal(args["placement"], &name) != nil || !slices.Contains(b.placementNames(ms), name) {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Supply a world and a listed placement tool"}
	}
	p, err := placement.InProject(context.Background(), b.placements, name)
	if err != nil {
		return errorResult(core.CodeInvalid, err.Error(), 0, nil), nil
	}
	return b.validateRecipe(p.Batch(target)), nil
}
