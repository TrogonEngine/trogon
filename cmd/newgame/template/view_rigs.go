package main

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/mods/placements"
	"github.com/trogonengine/mods/rigs"
)

// The starter draws the preset's body as a regular mesh and mounts rigid
// parts on animated sockets. A skinned renderer can also use pose.Skin.
func (v *view) initRig(store world.Store) error {
	g := v.game
	if g.Rigs == nil || g.Appearance == "" {
		return nil
	}
	pose, err := g.Rigs.Sample(g.Appearance, g.Motion, g.Elapsed())
	if err != nil {
		return err
	}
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
	instance := store.Get(g.Player, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	instance.Mesh = body
	instance.Color = mgl32.Vec4{pose.Color[0], pose.Color[1], pose.Color[2], 1}
	return nil
}

func (v *view) updateRig(ctx *core.SystemCtx, store world.Store) {
	if len(v.parts) == 0 {
		return
	}
	g := v.game
	pose, err := g.Rigs.Sample(g.Appearance, g.Motion, g.Elapsed())
	if err != nil || len(pose.Attachments) != len(v.parts) {
		return
	}
	transforms := world.Write[world.Transform](ctx, store)
	player := *transforms.Get(g.Player)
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
