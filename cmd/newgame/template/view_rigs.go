package main

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/mods/gameplay/placements"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Attachments and the body share one pose, sampled once per fixed tick.
func (v *view) initRig(store world.Store) error {
	g := v.game
	if g.Rigs == nil || g.Appearance == "" {
		return nil
	}
	playerRig, err := g.Rigs.NewPlayer(g.Appearance, g.Motion)
	if err != nil {
		return err
	}
	if err = playerRig.Seek(g.Elapsed()); err != nil {
		return err
	}
	pose := playerRig.Pose()
	body, err := uuid.Parse(pose.Mesh)
	if err != nil {
		return err
	}
	// Copy before spawning. Structural changes invalidate component pointers.
	player := *store.Get(g.Player, world.TransformComponentID).(*world.Transform)
	rollback := func(cause error) error {
		for _, entity := range v.parts {
			cause = errors.Join(cause, store.Destroy(entity))
		}
		v.parts = nil
		return cause
	}
	for _, part := range pose.Attachments {
		mesh, err := uuid.Parse(part.Mesh)
		if err != nil {
			return rollback(err)
		}
		transform := socketTransform(player, part.Model)
		id := placements.EntityID("@game:player/rig/" + part.ID)
		e, err := spawn(store, id, transform.Position, transform.Rotation, gfx.MeshInstanceComponentID)
		if !e.IsZero() {
			v.parts = append(v.parts, e)
		}
		if err != nil {
			return rollback(err)
		}
		store.Get(e, world.TransformComponentID).(*world.Transform).Scale = transform.Scale
		*store.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: mesh, Color: mgl32.Vec4{1, 1, 1, 1}}
	}
	v.actor = actorView{player: playerRig, id: store.ID(g.Player), last: player.Position}
	instance := store.Get(g.Player, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	instance.Mesh = body
	instance.Color = mgl32.Vec4{pose.Color[0], pose.Color[1], pose.Color[2], 1}
	return nil
}

func (v *view) updateRig(ctx *core.SystemCtx, store world.Store) {
	a := &v.actor
	if a.player == nil {
		return
	}
	g := v.game
	transforms := world.Write[world.Transform](ctx, store)
	body := transforms.Get(g.Player)
	dt := 1 / float64(ctx.Time().TickRate)
	if g.Moving && g.WalkMotion != "" {
		move := body.Position.Sub(a.last)
		if move[1] == 0 && move.LenSqr() > 0 {
			yaw := float32(math.Atan2(float64(move[0]), float64(move[2])))
			goal := mgl32.QuatRotate(yaw, mgl32.Vec3{0, 1, 0})
			body.Rotation = mgl32.QuatSlerp(body.Rotation, goal, float32(1-math.Exp(-16*dt)))
		}
	}
	a.last = body.Position
	if err := a.advance(g, dt); err != nil {
		a.report(err)
		return
	}
	pose := a.player.Pose()
	player := *body
	for i, entity := range v.parts {
		*transforms.Get(entity) = socketTransform(player, pose.Attachments[i].Model)
	}
}

// Both the starter player and the rig use positive uniform scales. Separate
// the socket's scale before converting its basis to a unit quaternion.
func socketTransform(player world.Transform, model rigs.Matrix) world.Transform {
	m := mgl32.Mat4(model)
	scale := float32(math.Hypot(math.Hypot(float64(m[0]), float64(m[1])), float64(m[2])))
	offset := m.Col(3).Vec3().Mul(player.Scale[0])
	basis := m.Mat3().Mul(1 / scale).Mat4()
	return world.Transform{
		Position: player.Position.Add(player.Rotation.Rotate(offset)),
		Rotation: player.Rotation.Mul(mgl32.Mat4ToQuat(basis)).Normalize(),
		Scale:    player.Scale.Mul(scale),
	}
}
