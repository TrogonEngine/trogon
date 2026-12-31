//go:build agentapi

package main

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/placement"
	"github.com/trogonengine/trogon/render/null"
)

func TestBridgePlacement(t *testing.T) {
	dir := t.TempDir()
	if _, err := placement.Create(dir, "stairs", placement.Example); err != nil {
		t.Fatal(err)
	}
	eng := startEngine(t, null.NewPlugin(null.Config{}), world.Transform{}.Schema())
	c := startBridge(t, eng, "-placements", dir)
	c.send("initialize", nil, false)
	c.send("notifications/initialized", nil, true)
	if got := string(c.send("tools/list", nil, false)); !strings.Contains(got, `"stairs"`) {
		t.Fatalf("missing placement tool")
	}
	const room = "edit:room1"
	c.ok("world", "create", map[string]any{"world": room}, nil)
	var proposal struct {
		Status  string
		Preview agent.BatchResult
		Apply   struct {
			Name      string
			Arguments map[string]any
		}
	}
	c.ok("cmd", "placement", map[string]any{"world": room, "placement": "stairs"}, &proposal)
	if proposal.Status != "validated" || proposal.Preview.Applied || !proposal.Preview.DryRun || proposal.Apply.Name != "cmd" {
		t.Fatal(proposal)
	}
	count := func() int {
		var r agent.EntityFindResult
		c.ok("entity", "find", map[string]any{"world": room, "with": []string{"world.transform"}}, &r)
		return len(r.Entities)
	}
	if count() != 0 {
		t.Fatal("preview changed scene")
	}
	var result agent.BatchResult
	c.ok("cmd", "batch", proposal.Apply.Arguments, &result)
	if !result.Applied || result.Spawned != 4 || count() != 4 {
		t.Fatal(result)
	}
	c.ok("cmd", "batch", proposal.Apply.Arguments, &result)
	if !result.Replayed || count() != 4 {
		t.Fatal("repeated application duplicated objects")
	}
}
