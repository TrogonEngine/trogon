package main

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/newgame/template/game"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/camera"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

var (
	dark   = mgl32.Vec4{.25, .25, .3, 1}
	bright = mgl32.Vec4{1, .7, .3, 1}

	// Any fixed IDs that the level does not use.
	cameraID = uuid.MustParse("7f0f7a52-6a31-4b0e-9a39-0d5b4c1affff")
	sunID    = uuid.MustParse("7f0f7a52-6a31-4b0e-9a39-0d5b4c1afffe")
)

// view gives the level's entities something to look at. Replace the test
// scene's shapes with your own models.
type view struct {
	core.BasePlugin
	game   *game.Game
	parts  []world.Entity
	actor  actorView
	camera world.Entity
	follow bool
	eye    camera.Follow
}

func (*view) ID() string { return "view" }
func (*view) Requires() []core.Capability {
	return []core.Capability{world.Capability, gfx.CapRenderer}
}

// Build registers the colour change of a lit beacon.
func (v *view) Build(app *core.App) error {
	if app.HasCapability(gfx.CapRenderer) {
		if err := v.registerSkin(app); err != nil {
			return err
		}
	}
	return app.MustResource[world.Systems]().AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{Name: "view.beacons", After: []string{"game.walk"}, Before: []string{physics.SystemStep, "world.flush"},
			Writes: core.Types(core.T[gfx.MeshInstance](), core.T[gfx.SceneLight](), core.T[world.Transform]()),
			Alone:  true}, // the camera casts through the world's physics.Space
		Run: func(ctx *core.SystemCtx, w *core.World, store world.Store) {
			if w != v.game.World {
				return
			}
			v.updateRig(ctx, store)
			if v.follow {
				tr := world.Write[world.Transform](ctx, store)
				space, _ := physics.SpaceOf(w)
				pose := v.eye.Update(space, tr.Get(v.game.Player).Position, 1/float32(max(ctx.Time().TickRate, 1)))
				*tr.Get(v.camera) = pose.Transform()
			}
			meshes, lights := world.Write[gfx.MeshInstance](ctx, store), world.Write[gfx.SceneLight](ctx, store)
			for i, e := range v.game.Beacons {
				color, look, power := dark, stoneLook, float32(0)
				if v.game.Lit[i] {
					color, look, power = bright, litLook, lampPower
				}
				if m := meshes.Get(e); m.Color != color {
					m.Color, m.Material = color, look.UUID()
					lights.Get(e).Intensity = power
				}
			}
		},
	})
}

// Init runs after the game's, which is registered first.
func (v *view) Init(app *core.App) error {
	// Build the pipelines now, so that no frame waits for a compile.
	if r, ok := app.MustResource[gfx.Renderer]().(*render.Renderer); ok {
		if err := r.PrewarmBuiltins(app.MustResource[gfx.Device]().(gfx.SurfaceDevice).SurfaceFormat()); err != nil {
			return err
		}
	}
	store, _ := world.StoreOf(v.game.World)
	if err := draw(store, v.game.Player, shapes.Sphere, mgl32.Vec4{.3, .7, 1, 1}); err != nil {
		return err
	}
	wear(store, v.game.Player, playerLook)
	if err := v.initRig(store); err != nil {
		return err
	}
	if v.actor.player != nil {
		if err := v.loadSkin(app); err != nil {
			return err
		}
	}
	for _, e := range v.game.Beacons {
		if err := draw(store, e, shapes.Cube, dark); err != nil {
			return err
		}
		wear(store, e, stoneLook)
		if err := lamp(store, e); err != nil {
			return err
		}
	}
	for _, obj := range v.game.Objects {
		mesh, err := store.Add(obj.Entity, gfx.MeshInstanceComponentID)
		if err != nil {
			return err
		}
		*mesh.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: obj.Mesh.UUID(), Color: obj.Color}
	}
	for _, place := range v.game.Places {
		if place.Hidden {
			continue
		}
		color := mgl32.Vec4{0.75, 0.35, 1, 1}
		if len(place.Actors) > 0 {
			color = mgl32.Vec4{0.15, 0.9, 0.5, 1}
		}
		if err := draw(store, place.Entity, shapes.Cube, color); err != nil {
			return err
		}
	}
	pose := camera.Look(mgl32.Vec3{0, 5.5, 11}, mgl32.Vec3{0, .6, 0})
	if v.follow {
		player := store.Get(v.game.Player, world.TransformComponentID).(*world.Transform).Position
		v.eye = camera.Follow{Offset: mgl32.Vec3{0, .32, 0}, Pitch: .49, Distance: 6.2, Lag: .1, Return: 8}
		pose = v.eye.Update(nil, player, 0)
	}
	cam, err := spawn(store, cameraID, pose.Position, pose.Rotation, gfx.CameraComponentID)
	if err != nil {
		return err
	}
	v.camera = cam
	*store.Get(cam, gfx.CameraComponentID).(*gfx.Camera) = gfx.Camera{FovY: .9, Near: .1, Clear: mgl32.Vec4{.05, .07, .1, 1}}
	return v.scenery(store)
}

func draw(store world.Store, e world.Entity, shape shapes.Shape, color mgl32.Vec4) error {
	m, err := store.Add(e, gfx.MeshInstanceComponentID)
	if err != nil {
		return err
	}
	*m.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: shapes.MeshGUID(shape).UUID(), Color: color}
	store.Get(e, world.TransformComponentID).(*world.Transform).Scale = mgl32.Vec3{.5, .5, .5}
	return nil
}

func spawn(store world.Store, id uuid.UUID, at mgl32.Vec3, turn mgl32.Quat, component core.ComponentID) (world.Entity, error) {
	e, err := store.Spawn(id)
	if err != nil {
		return e, err
	}
	t, err := store.Add(e, world.TransformComponentID)
	if err != nil {
		return e, err
	}
	*t.(*world.Transform) = world.Transform{Position: at, Rotation: turn, Scale: mgl32.Vec3{1, 1, 1}}
	_, err = store.Add(e, component)
	return e, err
}
