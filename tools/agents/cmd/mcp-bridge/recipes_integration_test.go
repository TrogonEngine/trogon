//go:build agentapi

package main

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestBridgeLightingRecipes(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no local sockets")
	}
	e := startEngine(t, null.NewPlugin(null.Config{}), world.Transform{}.Schema(), gfx.SceneLight{}.Schema(), gfx.SceneFog{}.Schema(), gfx.Sun{}.Schema())
	c := startBridge(t, e)
	c.send("initialize", nil, false)
	c.send("notifications/initialized", nil, true)
	list := string(c.send("tools/list", nil, false))
	for _, s := range []string{`"preview"`, `"recipe"`, `"god-rays"`, `"palm-uplight"`, `"warm-lamp"`} {
		if !strings.Contains(list, s) {
			t.Fatalf("tools/list missing %s", s)
		}
	}
	var guide agent.GuideResult
	c.ok("help", "guide", nil, &guide)
	if !slices.ContainsFunc(guide.Methods, func(m agent.MethodLine) bool { return m.Name == previewMethod }) {
		t.Fatal("missing preview")
	}
	var catalog discovery
	c.ok("help", "features", nil, &catalog)
	if len(catalog.Recipes) != 3 || !slices.Contains(catalog.Tools["cmd"], "preview") {
		t.Fatal(catalog)
	}
	var search discovery
	c.ok("help", "features", map[string]any{"query": "god rays"}, &search)
	if len(search.Results) == 0 || search.Results[0].Name != "god-rays" || search.Results[0].Kind != "recipe" {
		t.Fatal(search)
	}
	const room = "edit:room1"
	c.ok("world", "create", map[string]any{"world": room}, nil)
	type proposal struct {
		Status  string
		Preview agent.BatchResult
		Apply   struct {
			Name      string
			Arguments map[string]any
		}
	}
	check := func(args map[string]any) proposal {
		t.Helper()
		var p proposal
		c.ok("cmd", "preview", args, &p)
		if p.Status != "validated" || !p.Preview.DryRun || p.Preview.Applied || p.Apply.Name != "cmd" || p.Apply.Arguments["op"] != "batch" || p.Apply.Arguments["world"] != room || p.Apply.Arguments["idempotency_key"] == nil {
			t.Fatalf("invalid preview %+v", p)
		}
		return p
	}
	apply := func(p proposal) agent.BatchResult {
		t.Helper()
		var r agent.BatchResult
		c.ok(p.Apply.Name, "batch", p.Apply.Arguments, &r)
		return r
	}
	find := func(component string) []agent.Entity {
		t.Helper()
		var r agent.EntityFindResult
		c.ok("entity", "find", map[string]any{"world": room, "with": []string{component}, "components": []string{component, "world.transform"}}, &r)
		return r.Entities
	}
	params := search.Results[0].Example.(map[string]any)["arguments"].(map[string]any)
	params["world"] = room
	p := check(params)
	if len(find("gfx.sun")) != 0 || len(find("gfx.fog")) != 0 {
		t.Fatal("preview changed world")
	}
	if r := apply(p); !r.Applied || r.Spawned != 2 {
		t.Fatal(r)
	}
	if r := apply(p); !r.Replayed {
		t.Fatal("repeated apply duplicated lighting")
	}
	fog := find("gfx.fog")
	if len(fog) != 1 || string(fog[0].Values["gfx.fog"]["volumetric"]) != "true" || string(fog[0].Values["gfx.fog"]["steps"]) != "36" {
		t.Fatal(fog)
	}
	var noop proposal
	c.ok("cmd", "preview", params, &noop)
	if noop.Status != "unchanged" || noop.Apply.Arguments != nil {
		t.Fatal(noop)
	}
	setDensity := func(value float32) {
		c.ok("cmd", "batch", map[string]any{"world": room, "commands": []any{map[string]any{"op": "set", "entity": fog[0].ID, "component": "gfx.fog", "field": "density", "value": value}}}, nil)
	}
	setDensity(0)
	fix := check(params)
	if len(fix.Apply.Arguments["commands"].([]any)) != 1 || fix.Apply.Arguments["preconditions"] == nil {
		t.Fatal(fix)
	}
	setDensity(.03)
	c.fail("cmd", "batch", fix.Apply.Arguments, core.CodeConflict)
	for _, name := range []string{"palm-uplight", "warm-lamp"} {
		p = check(map[string]any{"world": room, "recipe": name, "position": []float32{3, 2, 1}})
		if r := apply(p); r.Spawned != 1 {
			t.Fatal(r)
		}
	}
	lights := find("gfx.light")
	if len(lights) != 2 || string(lights[0].Values["world.transform"]["position"]) != "[3,2,1]" {
		t.Fatal(lights)
	}
	c.ok("cmd", "batch", map[string]any{"world": room, "commands": []any{map[string]any{"op": "spawn", "entity": uid(18), "components": map[string]any{"gfx.sun": map[string]any{}}}}}, nil)
	c.fail("cmd", "preview", params, core.CodeConflict)
	e.api.SetReadOnly(true)
	var restricted discovery
	c.ok("help", "features", map[string]any{"kind": "recipe"}, &restricted)
	if restricted.Total != 0 || strings.Contains(string(c.send("tools/list", nil, false)), `"preview"`) {
		t.Fatal("read-only session offered edits")
	}
}
