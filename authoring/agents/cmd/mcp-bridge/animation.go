package main

import (
	"encoding/json"

	"github.com/trogonengine/trogon/authoring/editor/panels/clipreview"
	"github.com/trogonengine/trogon/authoring/editor/panels/landreview"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func animationTool() tool {
	index := map[string]any{"type": "integer", "minimum": 0}
	key := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"track", "frame"},
		"properties": map[string]any{
			"track": index, "frame": index,
			"value":  map[string]any{"description": "JSON value of the same type as the existing keys"},
			"delete": map[string]any{"type": "boolean"},
		},
	}
	return tool{Name: "animation", Description: "inspect returns one unsaved target and revision. propose queues one named variation for review and ends sharing. Supply revision, name and keys. Use zero-based track and frame. Set value to insert or change a key, or delete=true to remove it. Existing easing is preserved.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"op"},
			"properties": map[string]any{
				"op":       map[string]any{"type": "string", "enum": []string{"inspect", "propose"}},
				"revision": map[string]any{"type": "string"},
				"name":     map[string]any{"type": "string", "maxLength": 64},
				"keys":     map[string]any{"type": "array", "minItems": 1, "maxItems": 256, "items": key},
			},
		}}
}

func (b *bridge) reviewCall(name string, args map[string]json.RawMessage) (*toolResult, *rpcError) {
	kind, dir, call := "animation", b.animation, clipreview.Call
	if b.terrain != "" {
		kind, dir, call = "terrain", b.terrain, landreview.Call
	}
	if name != kind {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "only " + kind + " is available in this session"}
	}
	data, err := call(dir, args)
	if err != nil {
		return errorResult(core.CodeInvalid, err.Error(), 0, nil), nil
	}
	return &toolResult{Content: []content{{Type: "text", Text: string(data)}}}, nil
}
