//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type navTypes struct{ core.BasePlugin }

func (navTypes) ID() string                  { return "test.nav" }
func (navTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (navTypes) Build(app *core.App) error {
	return world.Register(app, world.Define[physics.Collider](physics.DefaultCollider()))
}

func TestNavigationQuery(t *testing.T) {
	h := newHarness(t, agentapi.Config{}, store.NewPlugin(), navTypes{})
	a := h.session("a", tokenA)
	const w = "edit:nav"
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	shape := func(n int, y float32, extents [3]float32) agent.BatchCommand {
		return agent.BatchCommand{Op: agent.OpSpawn, Entity: id(n), Components: map[string]map[string]json.RawMessage{
			"world.transform":  {"position": raw([3]float32{0, y, 0})},
			"physics.collider": {"half_extents": raw(extents)},
		}}
	}
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{shape(1, -.25, [3]float32{6, .25, 3}), shape(2, 2, [3]float32{.25, 2, 4})}}, nil)
	c := h.session("reader", tokenR)
	q := agent.NavigationParams{World: w, Start: []float64{-4, 0, 0}, Goal: []float64{4, 0, 0}}
	var got agent.NavigationResult
	c.ok(agent.MethodNavigation, q, &got)
	if got.Status == "complete" {
		t.Fatal("route through wall")
	}
	q.Ignore = id(2)
	c.ok(agent.MethodNavigation, q, &got)
	if got.Status != "complete" || got.Metres < 7 || len(got.Path) < 2 {
		t.Fatal(got)
	}
}
