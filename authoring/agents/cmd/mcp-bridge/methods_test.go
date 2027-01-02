//go:build agentapi

package main

import (
	"context"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/testing/playtest"
)

// waitFarm is the test engine's farm: every run lasts until it is stopped,
// except on seed 1.
func waitFarm() *agentapi.Farm {
	return &agentapi.Farm{Run: func(ctx context.Context, _ string, _ []byte, seeds []uint64, _ int) (playtest.FarmReport, error) {
		if seeds[0] != 1 {
			<-ctx.Done()
			return playtest.FarmReport{}, ctx.Err()
		}
		return playtest.FarmReport{Workers: 1, Results: []playtest.SeedResult{{Seed: 1}}}, nil
	}}
}

// TestBridgeQueriesJobsReloads: the query, performance, job and reload
// methods are ops of the bridge's tools, and their answers and error codes
// come through.
func TestBridgeQueriesJobsReloads(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no processes or sockets")
	}
	e := startEngine(t, null.NewPlugin(null.Config{}))
	c := startBridge(t, e)
	c.send("initialize", map[string]any{"protocolVersion": "2024-11-05"}, false)
	c.send("notifications/initialized", nil, true)
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(c.send("tools/list", nil, false), &list); err != nil {
		t.Fatal(err)
	}
	for tool, ops := range map[string][]string{"entity": {"get", "find"}, "perf": {"stats", "hitch"}, "job": {"status", "cancel"}, "scene": {"reload"}, "assets": {"reload"}} {
		i := slices.IndexFunc(list.Tools, func(tl struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}) bool {
			return tl.Name == tool
		})
		if i < 0 {
			t.Errorf("no tool %s", tool)
			continue
		}
		for _, op := range ops {
			if !strings.Contains(list.Tools[i].Description, op+": ") {
				t.Errorf("tool %s lacks op %s: %s", tool, op, list.Tools[i].Description)
			}
		}
	}

	c.ok("world", "create", map[string]any{"world": "edit:room1"}, nil)
	c.ok("cmd", "batch", map[string]any{"world": "edit:room1", "commands": roomCommands()}, nil)
	var found agent.EntityFindResult
	c.ok("entity", "find", map[string]any{"world": "edit:room1", "name": "WALL NORTH", "with": []string{"room.shape"},
		"bounds": map[string]any{"min": []int{-1, 0, -4}, "max": []int{1, 1, -2}}}, &found)
	if len(found.Entities) != 1 || found.Entities[0].ID.String() != uid(2) {
		t.Errorf("find: %+v", found.Entities)
	}
	var got agent.EntityGetResult
	c.ok("entity", "get", map[string]any{"world": "edit:room1", "entity": uid(2)}, &got)
	if len(got.Entity.Values) != 2 {
		t.Errorf("get: %+v", got.Entity)
	}

	farm := func(seed int) (res agent.JobResult) {
		c.ok("sim", "farm", map[string]any{"scenario": map[string]any{}, "seeds": []int{seed}, "job": true}, &res)
		return res
	}
	done := farm(1)
	for i := 0; done.Job.State == agent.JobRunning && i < 2000; i++ {
		time.Sleep(time.Millisecond)
		c.ok("job", "status", map[string]any{"job": done.Job.ID}, &done)
	}
	if done.Job.State != agent.JobDone || !strings.Contains(string(done.Result), `"seed":1`) {
		t.Errorf("job: %+v %s", done.Job, done.Result)
	}
	var stopped agent.JobResult
	c.ok("job", "cancel", map[string]any{"job": farm(2).Job.ID}, &stopped)
	if stopped.Job.State != agent.JobCancelled {
		t.Errorf("cancel: %+v", stopped.Job)
	}
	c.fail("job", "status", map[string]any{"job": "job-99"}, core.CodeNotFound)

	// The engine has no diagnostics plugin.
	c.fail("perf", "stats", nil, core.CodeNotFound)
	c.fail("perf", "hitch", nil, core.CodeNotFound)
	// Even with a cached write tool, a read-only switch takes effect immediately.
	e.api.SetReadOnly(true)
	c.fail("scene", "reload", map[string]any{"world": "edit:room1"}, core.CodeDenied)
	e.api.SetReadOnly(false)
	c.send("tools/list", nil, false)
	e.api.SetReadOnly(true)
	c.fail("assets", "reload", nil, core.CodeDenied)
	c.send("ping", nil, false) // drain events after the second denial
	if c.toolChanges != 2 {
		t.Errorf("expected one notification per read-only switch detected by a denied call, got %d", c.toolChanges)
	}
}

func TestBridgeReadOnlyRefreshAndShutdown(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no processes or sockets")
	}
	e := startEngine(t, null.NewPlugin(null.Config{}))
	t.Run("session", func(t *testing.T) {
		c := startBridge(t, e)
		c.send("initialize", map[string]any{"protocolVersion": "2025-06-18"}, false)
		c.send("notifications/initialized", nil, true)
		for _, readOnly := range []bool{false, true, false} {
			e.api.SetReadOnly(readOnly)
			var list struct{ Tools []tool }
			if err := json.Unmarshal(c.send("tools/list", nil, false), &list); err != nil {
				t.Fatal(err)
			}
			has := func(name string) bool {
				return slices.ContainsFunc(list.Tools, func(tl tool) bool { return tl.Name == name })
			}
			if !has("entity") || has("cmd") == readOnly || has("scene") == readOnly {
				t.Fatalf("incorrect catalog for read_only=%v", readOnly)
			}
			var guide agent.GuideResult
			c.ok("help", "guide", nil, &guide)
			for _, m := range guide.Methods {
				if !bridged(m.Name) {
					t.Errorf("session control %s exposed by the MCP guide", m.Name)
				}
			}
		}
		c.ok("world", "create", map[string]any{"world": "ws:scratch"}, nil)
		if c.toolChanges != 0 {
			t.Fatal("explicit discovery or unchanged guide caused a redundant notification")
		}
	})
	if got := e.api.Sessions(); len(got) != 0 {
		t.Fatalf("MCP shutdown left sessions: %v", got)
	}

	c := startBridge(t, e)
	c.send("initialize", nil, false)
	c.send("notifications/initialized", nil, true)
	c.send("tools/list", nil, false)
	// A session that the human closed is denied once, and another follows.
	for _, call := range [][2]string{{"world", "list"}, {"help", "guide"}} {
		for _, s := range e.api.Sessions() {
			if err := e.api.Kick(s.Session); err != nil {
				t.Fatal(err)
			}
		}
		c.fail(call[0], call[1], nil, core.CodeDenied)
		c.ok(call[0], call[1], nil, nil)
	}
	if c.toolChanges != 0 {
		t.Fatal("a new session with the same operations caused a notification")
	}
	e.api.Revoke("builder")
	c.fail("help", "guide", nil, core.CodeDenied)
	list := c.send("tools/list", nil, false)
	if c.toolChanges != 1 || !strings.Contains(string(list), `"tools":[]`) {
		t.Fatalf("revocation: %d notifications, catalog %s", c.toolChanges, list)
	}
}

func TestBridgeDiscoversProjectFeatures(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no local sockets")
	}
	e := startEngine(t, null.NewPlugin(null.Config{}))
	c := startBridge(t, e)
	c.send("initialize", map[string]any{"protocolVersion": "2025-06-18"}, false)
	c.send("notifications/initialized", nil, true)
	c.send("tools/list", nil, false)
	var catalog discovery
	c.ok("help", "features", nil, &catalog)
	if catalog.Status != "live" || catalog.SchemaStatus != "live" || !slices.Contains(catalog.Components, "room.transform") || len(catalog.SDK) != len(sdk) || !slices.Contains(catalog.Tools["cmd"], "batch") {
		t.Fatal(catalog)
	}
	var fields discovery
	c.ok("help", "features", map[string]any{"query": "position", "kind": "component"}, &fields)
	if len(fields.Results) != 1 || fields.Results[0].Name != "room.transform" || fields.Results[0].Fields["position"] == nil {
		t.Fatal(fields)
	}
	var edit discovery
	c.ok("help", "features", map[string]any{"query": "cmd.batch", "kind": "tool"}, &edit)
	if len(edit.Results) == 0 || edit.Results[0].Example == nil {
		t.Fatal(edit)
	}
	e.api.SetReadOnly(true)
	var restricted discovery
	c.ok("help", "features", nil, &restricted)
	if _, ok := restricted.Tools["cmd"]; ok {
		t.Fatal("advertised writes in read-only mode")
	}
	c.send("ping", nil, false)
	if c.toolChanges != 1 {
		t.Fatal("expected change notification", c.toolChanges)
	}
}
