package main

import (
	"log/slog"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/cmd/newgame/template/game"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
)

// The render-side clock affects only poses. Rules and cast permissions
// always come from the simulation, including during a blend.
type actorView struct {
	id            uuid.UUID
	player        *rigs.Player
	skin          *rigs.Skin
	renderer      gfx.Renderer
	mesh          gfx.MeshID
	last          mgl32.Vec3
	casting       float64
	warned, drawn bool
}

func (a *actorView) advance(g *game.Game, dt float64) error {
	clip := g.Motion
	if g.Moving && g.WalkMotion != "" {
		clip = g.WalkMotion
	}
	if g.Focused && g.CastMotion != "" && a.casting <= 0 {
		a.casting, _ = g.Rigs.Duration(g.CastMotion)
	}
	if a.casting > 0 {
		clip = g.CastMotion
		a.casting = max(0, a.casting-dt)
	}
	if err := a.player.Play(clip, .12); err != nil {
		return err
	}
	return a.player.Step(dt)
}

func (v *view) loadSkin(app *core.App) error {
	m, ok := app.Resource[*manager.Manager]()
	if !ok {
		return nil
	}
	skin, err := v.game.Rigs.LoadSkin(v.game.Appearance, m.Read)
	if err != nil {
		return err
	}
	v.actor.skin = skin
	return nil
}

// Scene extraction resolves body materials, submeshes, lighting and world
// transforms normally. Replace only the player mesh and joint palette.
func (v *view) registerSkin(app *core.App) error {
	return app.AddSystem(core.PostUpdate, core.System{
		Name: "view.skin", After: []string{scenerender.SystemExtract}, Before: []string{render.SystemPublish},
		WritesRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer]()),
		Run: func(ctx *core.SystemCtx) {
			a := &v.actor
			if a.skin == nil {
				return
			}
			pk := ctx.MustResource[*gfx.Packets]()
			if !pk.Extract(ctx.Time()) {
				return
			}
			r, ok := ctx.Resource[gfx.Renderer]()
			if !ok || r == nil {
				return
			}
			if err := a.draw(r, pk.Back()); err != nil {
				a.report(err)
			}
		},
	})
}

func (a *actorView) report(err error) {
	if !a.warned {
		slog.Warn("character animation", "err", err)
		a.warned = true
	}
}

func (a *actorView) draw(r gfx.Renderer, packet *gfx.FramePacket) error {
	// Device recovery closes old uploads. Mesh IDs belong to one renderer.
	if r != a.renderer {
		a.renderer, a.mesh, a.drawn = r, 0, false
	}
	if a.mesh == 0 {
		mesh, err := r.CreateMesh(a.skin.MeshData())
		if err != nil {
			return err
		}
		a.mesh = mesh
	}
	pose := a.player.Pose()
	n, err := a.skin.Apply(packet, a.id, a.mesh, pose)
	if err != nil || n == 0 {
		return err
	}
	// A mesh can be ready one frame before the asynchronous material uploads.
	// Tint only the temporary default material, never the final PBR draws.
	for i := range packet.Instances {
		in := &packet.Instances[i]
		if in.Entity == a.id && in.Material == 0 {
			if color, ok := a.skin.BaseColor(in.Submesh); ok {
				for k, v := range color {
					in.Color[k] *= v
				}
			}
		}
	}
	if !a.drawn {
		slog.Info("skinned player", "joints", len(pose.Joints), "submeshes", n, "vertices", len(a.skin.MeshData().Skin))
		a.drawn = true
	}
	return err
}

func (v *view) Shutdown(app *core.App) error {
	a := &v.actor
	if r, ok := app.Resource[gfx.Renderer](); ok && r != nil && r == a.renderer && a.mesh != 0 {
		mesh := a.mesh
		a.mesh = 0
		return r.DestroyMesh(mesh)
	}
	return nil
}
