package main

func terrainTool() tool {
	integer := map[string]any{"type": "integer"}
	point := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"x", "z", "height_cm"},
		"properties": map[string]any{"x": integer, "z": integer, "height_cm": integer},
	}
	layer := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"mode", "radius", "points"},
		"properties": map[string]any{
			"mode":    map[string]any{"type": "string", "enum": []string{"road", "river", "sculpt", "paint", "plant"}},
			"radius":  map[string]any{"type": "integer", "minimum": 1, "maximum": 128},
			"points":  map[string]any{"type": "array", "minItems": 1, "items": point},
			"biome":   map[string]any{"type": "string", "enum": []string{"grass", "water", "rock", "forest", "path"}},
			"spacing": map[string]any{"type": "integer", "minimum": 1, "maximum": 256},
			"asset":   map[string]any{"type": "string", "maxLength": 64},
		},
	}
	return tool{Name: "terrain", Description: "inspect returns the draft revision, ordered layers and ground samples near the camera focus. propose appends 1 to 16 layers for local review, then ends sharing. Supply revision, name and layers. X, Z, radius and spacing are whole metres. One point makes a dab, several form a spline. height_cm is an absolute road grade, negative river bed, signed sculpt offset, or 0 for paint and plant. Paint needs biome. Plant needs spacing and asset, with an empty asset to clear sites.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"op"},
			"properties": map[string]any{
				"op":       map[string]any{"type": "string", "enum": []string{"inspect", "propose"}},
				"revision": map[string]any{"type": "string"},
				"name":     map[string]any{"type": "string", "maxLength": 64},
				"layers":   map[string]any{"type": "array", "minItems": 1, "maxItems": 16, "items": layer},
			},
		}}
}
