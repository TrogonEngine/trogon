//go:build agentapi

package integration_test

import (
	"encoding/json"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// TestAgentReparentKeepWorld: cmd.batch's reparent with keep_world keeps
// the entity where it is in the world, writing its new local transform
// with the batch; under a uniformly scaled parent there is no warning,
// under a non-uniformly scaled, rotated one a shear_residual warning
// reports the size; without keep_world the entity moves with its new
// parent.
func TestAgentReparentKeepWorld(t *testing.T) {
	app, api := start(t)
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
	const w = "edit:keepworld"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)

	xf := func(pos [3]float32, deg float32, axis mgl32.Vec3, scale [3]float32) map[string]map[string]json.RawMessage {
		q := mgl32.QuatRotate(mgl32.DegToRad(deg), axis.Normalize())
		return map[string]map[string]json.RawMessage{"world.transform": {
			"position": raw(pos), "rotation": raw([4]float32{q.V[0], q.V[1], q.V[2], q.W}), "scale": raw(scale)}}
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Components: xf([3]float32{1, 0, -2}, 30, mgl32.Vec3{0, 1, 0}, [3]float32{2, 2, 2})},
		{Op: agent.OpSpawn, Entity: id(2), Components: xf([3]float32{-3, 1, 0}, 30, mgl32.Vec3{0, 1, 0}, [3]float32{1, 3, 0.5})},
		{Op: agent.OpSpawn, Entity: id(3), Components: xf([3]float32{3, 1, 0}, 45, mgl32.Vec3{0, 0, 1}, [3]float32{1, 1, 1})},
	}}, nil)

	placement := func() world.GlobalTransform {
		var g world.GlobalTransform
		inStore(t, app, w, func(s world.Store) {
			e, _ := s.Lookup(id(3))
			g, _ = world.WorldTransform(s, e)
		})
		return g
	}
	same := func(a, b world.GlobalTransform) bool {
		near := func(x, y mgl32.Vec3) bool { return x.Sub(y).Len() < 1e-5 }
		q := a.Rotation.Dot(b.Rotation)
		return near(a.Position, b.Position) && near(a.Scale, b.Scale) && (q > 1-1e-6 || q < -1+1e-6)
	}
	before := placement()

	reparent := func(parent uuid.UUID, keep, dry bool) agent.BatchResult {
		var res agent.BatchResult
		c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, DryRun: dry, Commands: []agent.BatchCommand{
			{Op: agent.OpReparent, Entity: id(3), Parent: parent, KeepWorld: keep}}}, &res)
		return res
	}

	if res := reparent(id(1), true, false); len(res.Warnings) != 0 || res.Fields != 3 {
		t.Fatalf("uniform parent: %d field writes, warnings %+v; want 3, none", res.Fields, res.Warnings)
	}
	if g := placement(); !same(g, before) {
		t.Fatalf("keep_world under a uniform parent moved the entity from %+v to %+v", before, g)
	}

	diags := func() []agent.Diagnostic {
		var d agent.DiagnosticsResult
		c.ok(agent.MethodWorldDiagnostics, agent.DiagnosticsParams{World: w}, &d)
		return d.Diagnostics
	}
	if d := diags(); len(d) != 0 {
		t.Fatalf("diagnostics before any shear: %+v", d)
	}

	// A dry run shows the transform writes and the warning, and changes
	// nothing, world.diagnostics included.
	dry := reparent(id(2), true, true)
	if d := diags(); len(d) != 0 {
		t.Fatalf("a dry run left diagnostics: %+v", d)
	}
	if len(dry.Warnings) != 1 || len(dry.Diff) != 4 || dry.Diff[1].Component != "world.transform" {
		t.Fatalf("dry run: warnings %+v, diff %+v", dry.Warnings, dry.Diff)
	}
	res := reparent(id(2), true, false)
	if len(res.Warnings) != 1 || res.Warnings[0].Code != "shear_residual" || res.Warnings[0].Entity != id(3) || res.Warnings[0].Size <= world.ShearTolerance {
		t.Fatalf("non-uniform, rotated parent: warnings %+v, want one shear_residual", res.Warnings)
	}
	if res.Warnings[0].Size != dry.Warnings[0].Size {
		t.Fatalf("the dry run reported %g, the batch %g", dry.Warnings[0].Size, res.Warnings[0].Size)
	}
	if g := placement(); !same(g, before) {
		t.Fatalf("keep_world under a sheared parent moved the entity from %+v to %+v", before, g)
	}
	// world.diagnostics keeps the residual until the entity is
	// reparented again.
	if d := diags(); len(d) != 1 || d[0].Kind != agent.DiagShearResidual || d[0].Entity != id(3) ||
		d[0].Size != res.Warnings[0].Size || d[0].Batch != res.Batch || d[0].Detail.Source != "engine" {
		t.Fatalf("diagnostics after the shear: %+v, want the batch's shear_residual", d)
	}

	// To the root: still in place, no warning. Without keep_world the
	// entity moves with its parent.
	if res := reparent(uuid.UUID{}, true, false); len(res.Warnings) != 0 || !same(placement(), before) {
		t.Fatalf("keep_world to the root: warnings %+v, placement %+v", res.Warnings, placement())
	}
	if d := diags(); len(d) != 0 {
		t.Fatalf("diagnostics after the reparent to the root: %+v", d)
	}
	reparent(id(1), false, false)
	if same(placement(), before) {
		t.Fatal("a plain reparent kept the world placement: the test proves nothing")
	}

	// keep_world belongs to reparent only, and needs a transform.
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(9), KeepWorld: true}}}, core.CodeInvalid)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{{Op: agent.OpSpawn, Entity: id(8)}}}, nil)
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(8), Parent: id(1), KeepWorld: true}}}, core.CodeInvalid)
}
