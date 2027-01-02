package main

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The game's own materials. Any fixed IDs do.
var (
	groundLook = assets.MustParseGUID("7f0f7a52-6a31-4b0e-9a39-0d5b4c1ae001")
	stoneLook  = assets.MustParseGUID("7f0f7a52-6a31-4b0e-9a39-0d5b4c1ae002")
	litLook    = assets.MustParseGUID("7f0f7a52-6a31-4b0e-9a39-0d5b4c1ae003")
	playerLook = assets.MustParseGUID("7f0f7a52-6a31-4b0e-9a39-0d5b4c1ae004")

	groundID = uuid.MustParse("7f0f7a52-6a31-4b0e-9a39-0d5b4c1afffd")
	skyID    = uuid.MustParse("7f0f7a52-6a31-4b0e-9a39-0d5b4c1afffc")
)

// looks returns the materials as assets. A colour of an entity's MeshInstance
// multiplies its material's.
func looks() [][]byte {
	look := func(id assets.GUID, name string, rough, coat float32, glow [3]float32) []byte {
		m := assets.DefaultMaterial()
		m.Name, m.Metallic, m.Roughness, m.Clearcoat, m.Emissive = name, 0, rough, coat, glow
		m.Features = m.DerivedFeatures()
		return assets.EncodeMaterial(id, &m)
	}
	return [][]byte{
		look(groundLook, "ground", .95, 0, [3]float32{}),
		look(stoneLook, "beacon", .7, 0, [3]float32{}),
		look(litLook, "lit beacon", .5, 0, [3]float32{3.2, 1.2, .2}),
		look(playerLook, "player", .35, .6, [3]float32{}),
	}
}

// scenery adds the sky, the sun and, in a level without objects of its own,
// the ground.
func (v *view) scenery(store world.Store) error {
	down := mgl32.QuatBetweenVectors(mgl32.Vec3{0, 0, -1}, mgl32.Vec3{-.8, -.5, -.45}.Normalize())
	sun, err := spawn(store, sunID, mgl32.Vec3{}, down, gfx.SunComponentID)
	if err != nil {
		return err
	}
	*store.Get(sun, gfx.SunComponentID).(*gfx.Sun) = gfx.Sun{Color: mgl32.Vec3{1.7, 1.45, 1.2}, Ambient: .12, Shadows: true, ShadowDistance: 45}
	sky, err := spawn(store, skyID, mgl32.Vec3{0, -.5, 0}, mgl32.QuatIdent(), gfx.SceneAirComponentID)
	if err != nil {
		return err
	}
	air := gfx.DefaultSceneAir()
	air.Haze, air.Scale = 1.5, 12 // the horizon is near, so the air is thick
	*store.Get(sky, gfx.SceneAirComponentID).(*gfx.SceneAir) = air
	if len(v.game.Objects) > 0 {
		return nil
	}
	ground, err := spawn(store, groundID, mgl32.Vec3{0, -.5, 0}, mgl32.QuatIdent(), gfx.MeshInstanceComponentID)
	if err != nil {
		return err
	}
	store.Get(ground, world.TransformComponentID).(*world.Transform).Scale = mgl32.Vec3{3000, 1, 3000}
	*store.Get(ground, gfx.MeshInstanceComponentID).(*gfx.MeshInstance) = gfx.MeshInstance{
		Mesh: shapes.MeshGUID(shapes.Floor).UUID(), Material: groundLook.UUID(), Color: mgl32.Vec4{.12, .16, .15, 1}}
	return nil
}

// wear gives an entity a material.
func wear(store world.Store, e world.Entity, look assets.GUID) {
	store.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Material = look.UUID()
}

// lamp adds the light that a beacon gives once it is lit.
func lamp(store world.Store, e world.Entity) error {
	l, err := store.Add(e, gfx.SceneLightComponentID)
	if err != nil {
		return err
	}
	light := gfx.DefaultSceneLight()
	light.Color, light.Intensity, light.Range = mgl32.Vec3{1, .55, .15}, 0, 7
	*l.(*gfx.SceneLight) = light
	return nil
}

const lampPower = 6
