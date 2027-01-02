package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

const previewMethod = "cmd.preview"

// A recipe declares every field it might write. The same data drives
// discovery, the dry run and the separate request offered to the client.
type sceneRecipe struct {
	name, summary string
	objects       []lightingObject
}

type lightingObject struct {
	name, component string
	position        [3]float32
	rotation        [4]float32
	fields          map[string]any
	// Only these settings may be enabled on a pre-existing sun or fog.
	enable []string
}

var lightingRecipes = []sceneRecipe{
	{
		name:    "god-rays",
		summary: "Enable god rays through shadowed volumetric fog. Reuse the scene sun and fog or add missing ones. Look towards the sun through branches or gaps between buildings to see shafts.",
		objects: []lightingObject{
			{
				name: "Low sun", component: "gfx.sun", rotation: [4]float32{-.9945219, 0, 0, .10452846},
				fields: map[string]any{"color": [3]float32{1.65, .95, .55}, "ambient": .22, "shadows": true, "shadow_distance": 56},
				enable: []string{"shadows"},
			},
			{
				name: "Sunlit mist", component: "gfx.fog", position: [3]float32{0, 1.5, 0}, rotation: [4]float32{0, 0, 0, 1},
				fields: map[string]any{
					"color": [3]float32{.24, .3, .4}, "density": .0053, "start": 2.4, "falloff": .13, "sun": .035,
					"volumetric": true, "sun_shafts": [3]float32{1.55, 1.41, 1.26}, "sun_shaft_distance": 24,
					"distance": 95, "steps": 36, "anisotropy": .18,
				},
				enable: []string{"volumetric", "density", "sun_shafts"},
			},
		},
	},
	{
		name:    "warm-lamp",
		summary: "Place a warm shadow-casting point light inside a street lamp. Position is the bulb centre in world metres.",
		objects: []lightingObject{{
			name: "Warm street lamp", component: "gfx.light", position: [3]float32{0, 2.8, 0}, rotation: [4]float32{0, 0, 0, 1},
			fields: map[string]any{"type": 0, "color": [3]float32{1, .59, .28}, "intensity": 16, "range": 8, "shadows": true, "volumetric": .6},
		}},
	},
	{
		name:    "palm-uplight",
		summary: "Aim a green spot light up a palm tree from just above the ground. Adds light only. Set position beside the trunk in world metres.",
		objects: []lightingObject{{
			name: "Palm uplight", component: "gfx.light", position: [3]float32{0, .12, 0}, rotation: [4]float32{.70710677, 0, 0, .70710677},
			fields: map[string]any{"type": 1, "color": [3]float32{.22, 1, .37}, "intensity": 10, "range": 9,
				"inner": .2, "outer": .52, "shadows": true, "volumetric": .18},
		}},
	},
}

func (o lightingObject) components() map[string]map[string]any {
	return map[string]map[string]any{
		"world.transform": {"position": o.position, "rotation": o.rotation, "scale": [3]float32{1, 1, 1}},
		o.component:       o.fields,
	}
}

func (r sceneRecipe) placeable() bool {
	return len(r.objects) == 1 && r.objects[0].component == "gfx.light"
}

func (r sceneRecipe) example() any {
	args := map[string]any{"op": "preview", "recipe": r.name, "world": "<world>"}
	if r.placeable() {
		args["position"] = r.objects[0].position
	}
	return map[string]any{"name": "cmd", "arguments": args}
}

func (d *discovery) recipeFeatures(recipes []sceneRecipe, kind string) []feature {
	if len(recipes) == 0 {
		return nil
	}
	d.Usage += " Use cmd.preview for a dry run. Review preview.diff before sending the returned apply request unchanged."
	var rows []feature
	if kind != "recipe" {
		rows = append(rows, feature{Kind: "tool", Name: previewMethod, Summary: previewHint(recipes), Example: recipes[0].example()})
	}
	if kind != "tool" {
		for _, r := range recipes {
			rows = append(rows, feature{Kind: "recipe", Name: r.name, Summary: r.summary, Example: r.example()})
		}
	}
	return rows
}

func canPreview(ms []agent.MethodInfo) bool {
	return localDiscovery(ms) && !listed(ms, previewMethod) && listed(ms, agent.MethodCmdBatch) && listed(ms, agent.MethodSchemaComponents)
}

func matchingRecipes(ms []agent.MethodInfo, components []feature) []sceneRecipe {
	if !canPreview(ms) {
		return nil
	}
	defs := make(map[string]map[string]json.RawMessage, len(components))
	for _, c := range components {
		defs[c.Name] = c.Fields
	}
	var matches []sceneRecipe
next:
	for _, r := range lightingRecipes {
		for _, o := range r.objects {
			if len(o.enable) > 0 && !listed(ms, agent.MethodEntityFind) {
				continue next
			}
			for component, fields := range o.components() {
				for key := range fields {
					var prop struct {
						Class    string `json:"x-god3-class"`
						ReadOnly bool   `json:"readOnly"`
					}
					if json.Unmarshal(defs[component][key], &prop) != nil || prop.Class != "authored" || prop.ReadOnly {
						continue next
					}
				}
			}
		}
		matches = append(matches, r)
	}
	return matches
}

func (b *bridge) liveRecipes(ms []agent.MethodInfo) []sceneRecipe {
	if b.eng.conn == nil || b.eng.methods == nil || !canPreview(ms) {
		return nil
	}
	return matchingRecipes(ms, b.componentFeatures(&discovery{}))
}

func recipeNames(rs []sceneRecipe) []string {
	names := make([]string, len(rs))
	for i, r := range rs {
		names[i] = r.name
	}
	return names
}

func previewHint(rs []sceneRecipe) string {
	return "Dry-run a scene recipe and return a diff with a separate cmd.batch request. Choose from " + strings.Join(recipeNames(rs), ", ") + ". (world, recipe, position?)"
}

func addPreview(list []tool, rs []sceneRecipe) {
	if len(rs) == 0 {
		return
	}
	for i := range list {
		t := &list[i]
		if t.Name != "cmd" {
			continue
		}
		t.Description += "\npreview: " + previewHint(rs)
		props := t.InputSchema["properties"].(map[string]any)
		op := props["op"].(map[string]any)
		op["enum"] = append(op["enum"].([]string), "preview")
		props["recipe"] = map[string]any{"type": "string", "enum": recipeNames(rs)}
		if slices.ContainsFunc(rs, sceneRecipe.placeable) {
			props["position"] = map[string]any{"type": "array", "minItems": 3, "maxItems": 3, "items": map[string]any{"type": "number"}, "description": "Local lights only. World [x, y, z] in metres, Y up."}
		}
	}
}

func (b *bridge) preview(ms []agent.MethodInfo, args map[string]json.RawMessage) (*toolResult, *rpcError) {
	var world, name string
	var position []*float32
	pos, supplied := args["position"]
	if len(args) != 2 && !supplied || len(args) != 3 && supplied ||
		json.Unmarshal(args["world"], &world) != nil || strings.TrimSpace(world) == "" || world == "<world>" ||
		json.Unmarshal(args["recipe"], &name) != nil || name == "" ||
		supplied && (json.Unmarshal(pos, &position) != nil || len(position) != 3 || slices.Contains(position, nil)) {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Supply world and recipe. Only local lights take an optional [x, y, z] position."}
	}
	for _, r := range b.liveRecipes(ms) {
		if r.name != name {
			continue
		}
		if position != nil && !r.placeable() {
			return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "This recipe uses scene-wide lighting and takes no position"}
		}
		batch := agent.BatchParams{World: world, Label: "Lighting / " + r.name}
		for _, o := range r.objects {
			for i, v := range position {
				o.position[i] = *v
			}
			if failure := b.planObject(&batch, o); failure != nil {
				return failure, nil
			}
		}
		if len(batch.Commands) == 0 {
			return &toolResult{Content: []content{{Type: "text", Text: `{"status":"unchanged","message":"The existing sun and fog already have this effect enabled."}`}}}, nil
		}
		return b.validateRecipe(batch), nil
	}
	return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Recipe unavailable in this session. Check help.features with kind recipe."}
}

func (b *bridge) planObject(batch *agent.BatchParams, o lightingObject) *toolResult {
	if len(o.enable) > 0 {
		params, _ := json.Marshal(agent.EntityFindParams{World: batch.World, With: []string{o.component}, Components: []string{o.component}, Limit: 2})
		raw, failure := b.forward(agent.MethodEntityFind, params)
		if failure != nil {
			return failure
		}
		var found agent.EntityFindResult
		if json.Unmarshal(raw, &found) != nil || found.Entities == nil {
			return errorResult(core.CodeInternal, "Incomplete entity.find result for "+o.component, 0, nil)
		}
		if found.Truncated || found.NextCursor != "" || len(found.Entities) > 1 {
			return errorResult(core.CodeConflict, "Multiple "+o.component+" entities found. Resolve the duplicate before previewing.", 0, nil)
		}
		if len(found.Entities) == 1 {
			return enableLighting(batch, o, found.Entities[0])
		}
	}
	cmd := agent.BatchCommand{Op: agent.OpSpawn, Entity: uuid.NewV4(), Name: o.name, Components: map[string]map[string]json.RawMessage{}}
	for name, fields := range o.components() {
		values := make(map[string]json.RawMessage, len(fields))
		for k, v := range fields {
			values[k], _ = json.Marshal(v)
		}
		cmd.Components[name] = values
	}
	batch.Commands = append(batch.Commands, cmd)
	return nil
}

// Preserve existing placement, colour and nonzero artistic choices. Never
// replace a singleton or create a duplicate when a field cannot be read.
func enableLighting(batch *agent.BatchParams, o lightingObject, e agent.Entity) *toolResult {
	if e.ID == (uuid.UUID{}) || !slices.Contains(e.Components, "world.transform") {
		return errorResult(core.CodeConflict, "Existing "+o.component+" needs a world.transform before previewing.", 0, nil)
	}
	for _, key := range o.enable {
		raw := e.Values[o.component][key]
		var enabled bool
		var err error
		switch key {
		case "density":
			var v float32
			err = json.Unmarshal(raw, &v)
			enabled = v > 0
		case "sun_shafts":
			var v [3]float32
			err = json.Unmarshal(raw, &v)
			enabled = v != [3]float32{}
		default:
			err = json.Unmarshal(raw, &enabled)
		}
		if err != nil || bytes.Equal(raw, []byte("null")) {
			return errorResult(core.CodeConflict, "Cannot inspect existing "+o.component+"."+key, 0, nil)
		}
		if !enabled {
			value, _ := json.Marshal(o.fields[key])
			batch.Commands = append(batch.Commands, agent.BatchCommand{Op: agent.OpSet, Entity: e.ID, Component: o.component, Field: key, Value: value})
		}
	}
	pc := agent.Precondition{Entity: e.ID, Rev: e.Revision}
	if !slices.Contains(batch.Preconditions, pc) {
		batch.Preconditions = append(batch.Preconditions, pc)
	}
	return nil
}

func (b *bridge) validateRecipe(batch agent.BatchParams) *toolResult {
	batch.DryRun = true
	raw, _ := json.Marshal(batch)
	result, failure := b.forward(agent.MethodCmdBatch, raw)
	if failure != nil {
		return failure
	}
	var check agent.BatchResult
	if json.Unmarshal(result, &check) != nil || !check.DryRun || check.Applied {
		return errorResult(core.CodeInternal, "The engine did not confirm the dry run. Inspect the world before retrying.", 0, nil)
	}
	batch.DryRun = false
	batch.IdempotencyKey = uuid.NewV4().String()
	args := struct {
		Op string `json:"op"`
		agent.BatchParams
	}{Op: "batch", BatchParams: batch}
	out, _ := json.Marshal(map[string]any{"status": "validated", "preview": result, "apply": map[string]any{"name": "cmd", "arguments": args}})
	return &toolResult{Content: []content{{Type: "text", Text: string(out)}}}
}
