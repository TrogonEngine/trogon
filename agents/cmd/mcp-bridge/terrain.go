package main

func terrainTool() tool {
	integer := map[string]any{"type": "integer"}
	point := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"x", "z", "height_cm"},
		"properties": map[string]any{"x": integer, "z": integer, "height_cm": integer},
	}
	biome := map[string]any{"type": "string", "enum": []string{"grass", "water", "rock", "forest", "path"}}
	layer := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"mode", "radius", "points"},
		"properties": map[string]any{
			"mode":    map[string]any{"type": "string", "enum": []string{"road", "river", "sculpt", "paint", "plant"}},
			"radius":  map[string]any{"type": "integer", "minimum": 1, "maximum": 128},
			"points":  map[string]any{"type": "array", "minItems": 1, "items": point},
			"biome":   biome,
			"mask":    biome,
			"exclude": map[string]any{"type": "boolean"},
			"density": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
			"spacing": map[string]any{"type": "integer", "minimum": 1, "maximum": 256},
			"asset":   map[string]any{"type": "string", "maxLength": 64},
		},
	}
	position := map[string]any{"type": "integer", "minimum": 1, "maximum": 128}
	edit := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"action", "index"},
		"properties": map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"replace", "move", "delete", "enable", "disable"}},
			"index":  position, "to": position, "layer": layer,
		},
	}
	return tool{Name: "terrain", Description: "inspect returns the draft revision, ordered layers and ground samples near the camera focus. propose queues one draft for Studio review and ends sharing. Supply revision, name and 1 to 16 changes total. Apply edits in order, then append layers. Each edit uses a one-based index in the current stack. Only move takes to (final position). Only replace takes layer (complete stroke, keeps disabled state). X, Z, radius and spacing are whole metres. One point makes a dab, several form a spline. height_cm is an absolute road grade, negative river bed, signed sculpt offset, or 0 for paint and plant. Use mask to restrict a brush to a previous biome, or exclude:true to skip that biome. Paint needs biome. Plant needs spacing and asset, with an empty asset to clear sites. Optional density selects 1–100 percent of those sites.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"op"},
			"properties": map[string]any{
				"op":       map[string]any{"type": "string", "enum": []string{"inspect", "propose"}},
				"revision": map[string]any{"type": "string"},
				"name":     map[string]any{"type": "string", "maxLength": 64},
				"edits":    map[string]any{"type": "array", "minItems": 1, "maxItems": 16, "items": edit},
				"layers":   map[string]any{"type": "array", "minItems": 1, "maxItems": 16, "items": layer},
			},
		}}
}
