//go:build agentapi

package integration_test

import (
	"encoding/json"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// TestAgentReparentLinkedKeepWorld: one batch reparents entities that hang on
// each other with keep_world, and all of them stay where they are.
func TestAgentReparentLinkedKeepWorld(t *testing.T) {
	app, api := start(t)
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
	const w = "edit:keepworld-batch"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)

	spawn := func(n int, parent uuid.UUID, x, deg float32) agent.BatchCommand {
		q := mgl32.QuatRotate(mgl32.DegToRad(deg), mgl32.Vec3{0, 1, 0})
		return agent.BatchCommand{Op: agent.OpSpawn, Entity: id(n), Parent: parent, Components: map[string]map[string]json.RawMessage{
			"world.transform": {"position": raw([3]float32{x, 1, 0}), "rotation": raw([4]float32{q.V[0], q.V[1], q.V[2], q.W})}}}
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		spawn(1, uuid.UUID{}, 5, 30), spawn(2, uuid.UUID{}, -3, 45), spawn(3, uuid.UUID{}, 2, 60), spawn(4, id(1), 1, 10)}}, nil)

	placements := func() (out [4]world.GlobalTransform) {
		inStore(t, app, w, func(s world.Store) {
			for i := range out {
				e, _ := s.Lookup(id(i + 1))
				out[i], _ = world.WorldTransform(s, e)
			}
		})
		return out
	}
	before := placements()
	reparent := func(entity int, parent uuid.UUID) agent.BatchCommand {
		return agent.BatchCommand{Op: agent.OpReparent, Entity: id(entity), Parent: parent, KeepWorld: true}
	}
	for _, step := range [][]agent.BatchCommand{
		{reparent(2, id(1)), reparent(3, id(2))},                                 // under one just moved
		{reparent(2, uuid.UUID{}), reparent(3, id(4))},                           // out from under it
		{reparent(3, id(2)), reparent(3, id(1)), reparent(2, id(3))},             // twice
		{reparent(2, uuid.UUID{}), reparent(3, uuid.UUID{}), reparent(4, id(2))}, // back to the root
	} {
		var res agent.BatchResult
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: step}, &res)
		if len(res.Warnings) != 0 {
			t.Fatalf("%+v: warnings %+v", step, res.Warnings)
		}
		for i, g := range placements() {
			q := g.Rotation.Dot(before[i].Rotation)
			if g.Position.Sub(before[i].Position).Len() > 1e-5 || g.Scale.Sub(before[i].Scale).Len() > 1e-5 || q < 1-1e-6 && q > -1+1e-6 {
				t.Fatalf("%+v moved entity %d from %+v to %+v", step, i+1, before[i], g)
			}
		}
	}
}
