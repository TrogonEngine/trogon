package main

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

const discoveryIntro = `Trogon game engine. Start with help {"op":"features"} to see session tools, live components, scene recipes and Go SDK features. Search by goal, e.g. help {"op":"features","query":"god rays"}. When listed, cmd.preview checks a recipe against a world without applying it. SDK entries require Go code. Discovery never changes the project.`
const sdkIntro = `Trogon Go SDK catalog only. Use help {"op":"features"} to browse or {"op":"features","query":"ocean"} for implementation guidance and go doc commands. No engine is connected.`
const featureHint = "Discover game features by goal. Browse available tools and examples, component fields and Go SDK recipes for god rays, water, animation, worlds, physics, AI, audio, UI and testing."

var featureKinds = []string{"all", "tool", "component", "recipe", "sdk"}

func listed(ms []agent.MethodInfo, name string) bool {
	return slices.ContainsFunc(ms, func(m agent.MethodInfo) bool { return m.Name == name })
}

// Prefer an actual host operation when present. A rejected session gets
// no synthetic operations, just as it gets no host operations.
func localDiscovery(ms []agent.MethodInfo) bool {
	return listed(ms, agent.MethodHelpGuide) && !listed(ms, "help.features")
}

func addDiscovery(tools []tool, ms []agent.MethodInfo) {
	if !localDiscovery(ms) {
		return
	}
	for i := range tools {
		t := &tools[i]
		if t.Name != "help" {
			continue
		}
		t.Description = "features: " + featureHint + " (query?, kind?, offset?, limit?)\n" + t.Description
		props := t.InputSchema["properties"].(map[string]any)
		op := props["op"].(map[string]any)
		op["enum"] = append([]string{"features"}, op["enum"].([]string)...)
		props["query"] = map[string]any{"type": "string", "description": "Search by goal, operation, component, field or Go symbol. Omit for an overview.", "maxLength": 180}
		props["kind"] = map[string]any{"type": "string", "enum": featureKinds}
		props["offset"] = map[string]any{"type": "integer", "minimum": 0}
		props["limit"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "default": 8}
	}
}

type feature struct {
	Kind    string                     `json:"kind"`
	Name    string                     `json:"name"`
	Summary string                     `json:"summary"`
	Example any                        `json:"example,omitempty"`
	Fields  map[string]json.RawMessage `json:"fields,omitempty"`
	Lookup  string                     `json:"go_doc,omitempty"`
}

type discovery struct {
	Status       string              `json:"status"`
	Tools        map[string][]string `json:"tools,omitempty"`
	Components   []string            `json:"components,omitempty"`
	Recipes      []string            `json:"recipes,omitempty"`
	SchemaStatus string              `json:"schema_status,omitempty"`
	SDK          []string            `json:"sdk_topics,omitempty"`
	Results      []feature           `json:"results,omitempty"`
	Total        int                 `json:"total"`
	Next         int                 `json:"next_offset,omitempty"`
	Usage        string              `json:"usage"`
}

// Only fetch the registered component schema for an authorized live
// session. Never enumerate world contents, read files or run an example.
func (b *bridge) componentFeatures(d *discovery) []feature {
	raw, fault, err := b.eng.call(agent.MethodSchemaComponents, json.RawMessage("{}"))
	var data struct {
		Schema struct {
			Defs map[string]struct {
				Description string
				Properties  map[string]json.RawMessage
			} `json:"$defs"`
		}
	}
	if err != nil || fault != nil || json.Unmarshal(raw, &data) != nil || data.Schema.Defs == nil {
		d.SchemaStatus = "unavailable"
		return nil
	}
	d.SchemaStatus = "live"
	var rows []feature
	for name, c := range data.Schema.Defs {
		rows = append(rows, feature{Kind: "component", Name: name, Summary: c.Description, Fields: c.Properties})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

// Only return examples for operations the host lists. World placeholders
// must be filled from world.list. Never suggest an implicit edit target.
var examples = map[string]string{
	"world.list":        `{}`,
	"schema.components": `{}`,
	"schema.commands":   `{}`,
	"world.tree":        `{"world":"<world>","limit":25}`,
	"entity.find":       `{"world":"<world>","name":"Lamp"}`,
	"selection.get":     `{"world":"<world>"}`,
	"cmd.batch":         `{"world":"<world>","dry_run":true,"commands":[{"op":"spawn","name":"Marker","entity":"c3c4a1e8-a878-4455-bb15-7258af723729"}]}`,
	"viewport.capture":  `{"world":"<world>","width":320,"height":180,"with_ids":true}`,
	"viewport.describe": `{"world":"<world>"}`,
	"sim.step":          `{"world":"ws:<id>","ticks":1}`,
	"sim.snapshot":      `{"world":"ws:<id>"}`,
	"sim.state_hash":    `{"world":"ws:<id>"}`,
	"logs.tail":         `{"level":"info"}`,
}

func toolFeature(m agent.MethodInfo) feature {
	f := feature{Kind: "tool", Name: m.Name, Summary: m.Doc + addInputs(map[string]any{}, m.Name)}
	switch m.Name {
	case agent.MethodCmdBatch:
		f.Summary += " Spawn entities, add components and set fields. Preview changes with dry_run."
	case agent.MethodViewportCapture:
		f.Summary += " Take a screenshot for visual verification."
	}
	if raw, ok := examples[m.Name]; ok {
		var args map[string]any
		if json.Unmarshal([]byte(raw), &args) == nil {
			args["op"] = m.Op()
			f.Example = map[string]any{"name": m.Group(), "arguments": args}
		}
	}
	return f
}

func (b *bridge) features(ms []agent.MethodInfo, args map[string]json.RawMessage) (*toolResult, *rpcError) {
	q := struct {
		Query  string `json:"query"`
		Kind   string `json:"kind"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}{Kind: "all", Limit: 8}
	raw, _ := json.Marshal(args)
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || q.Limit < 1 || q.Limit > 20 || q.Offset < 0 || len([]rune(q.Query)) > 180 || !slices.Contains(featureKinds, q.Kind) {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "Use query (up to 180 characters), kind (" + strings.Join(featureKinds, ", ") + "), limit (1 to 20) and nonnegative offset"}
	}
	d := discovery{Status: "live", Usage: "Search help.features with query or kind. SDK entries require Go code. Use schema fields as data. Replace <world> with a world from world.list. Use fresh UUIDs when writing a new batch."}
	live := b.eng.conn != nil && b.eng.methods != nil
	if b.eng.sdkOnly {
		d.Status, d.Usage = "sdk_only", sdkIntro
	} else if !live {
		d.Status = "provisional"
		d.Usage += " Host unavailable. Reconnect and check tools/list before use."
	}
	var rows []feature
	if !b.eng.sdkOnly && (q.Kind == "all" || q.Kind == "tool") {
		for _, m := range ms {
			if bridged(m.Name) {
				rows = append(rows, toolFeature(m))
			}
		}
	}
	includeComponents := q.Kind == "all" || q.Kind == "component"
	includeRecipes := q.Kind != "component" && q.Kind != "sdk" && canPreview(ms)
	if includeComponents || includeRecipes {
		d.SchemaStatus = "not advertised"
		var components []feature
		if live && listed(ms, agent.MethodSchemaComponents) {
			components = b.componentFeatures(&d)
		}
		if includeComponents {
			rows = append(rows, components...)
		}
		if includeRecipes {
			rows = append(rows, d.recipeFeatures(matchingRecipes(ms, components), q.Kind)...)
		}
	}
	if q.Kind == "all" || q.Kind == "sdk" {
		for _, r := range sdk {
			rows = append(rows, feature{Kind: "sdk", Name: r.Feature, Summary: r.Build, Lookup: r.lookup()})
		}
	}
	q.Query = strings.ToLower(strings.TrimSpace(q.Query))
	if q.Kind == "all" && q.Query == "" && args["limit"] == nil && args["offset"] == nil {
		d.Tools = map[string][]string{}
		for _, f := range rows {
			switch f.Kind {
			case "tool":
				name, op, _ := strings.Cut(f.Name, ".")
				d.Tools[name] = append(d.Tools[name], op)
			case "component":
				d.Components = append(d.Components, f.Name)
			case "recipe":
				d.Recipes = append(d.Recipes, f.Name)
			case "sdk":
				d.SDK = append(d.SDK, f.Name)
			}
		}
		d.Total = len(rows)
	} else {
		found := searchFeatures(rows, q.Query)
		d.Total = len(found)
		start := min(q.Offset, d.Total)
		end := min(start+q.Limit, d.Total)
		d.Results = found[start:end]
		if end < d.Total {
			d.Next = end
		}
	}
	out, _ := json.Marshal(d)
	return &toolResult{Content: []content{{Type: "text", Text: string(out)}}}, nil
}

func searchFeatures(rows []feature, query string) []feature {
	if query == "" {
		return rows
	}
	words := strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	type match struct {
		f     feature
		score int
	}
	var hits []match
	for _, f := range rows {
		name := strings.ToLower(f.Name)
		details := strings.ToLower(f.Summary + " " + f.Lookup)
		for field := range f.Fields {
			details += " " + strings.ToLower(field)
		}
		n := 0
		if name == query || strings.ReplaceAll(name, "-", " ") == query {
			n += 100
		} else if strings.Contains(name, query) {
			n += 30
		}
		for _, w := range words {
			switch w {
			case "a", "an", "the", "to", "with", "how", "do", "i", "for", "build", "make", "add", "in":
				continue
			}
			if strings.Contains(name, w) {
				n += 6
			} else if strings.Contains(details, w) {
				n += 2
			}
		}
		if n > 0 {
			hits = append(hits, match{f, n})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := make([]feature, len(hits))
	for i, h := range hits {
		out[i] = h.f
	}
	return out
}
