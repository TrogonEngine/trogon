package gfx

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// Components of the sky. A world has at most one of each but SceneFogVolume;
// the first counts. What moves in them follows the simulation's time, and
// stands still in a world that is edited.

// SceneFogVolume is a [weather.FogVolume] around the entity's
// world.global_transform.
//
//god3:component name=gfx.fog_volume id=30 version=1
type SceneFogVolume struct {
	// Shape is 0 for a box, 1 for an ellipsoid and 2 for an upright cylinder.
	Shape uint8 `god3:"id=1,name=shape,class=authored,max=2"`
	// Size is its width, height and depth, times the entity's scale.
	Size mgl32.Vec3 `god3:"id=2,name=size,class=authored,min=0,unit=m"`
	// Color is the share of the light it scatters, and Density the
	// extinction per metre.
	Color   mgl32.Vec3 `god3:"id=3,name=color,class=authored,min=0,max=1,colour"`
	Density float32    `god3:"id=4,name=density,class=authored,min=0,unit=1/m"`
	// Edge is over how far it fades in. Falloff thins it upward.
	Edge    float32 `god3:"id=5,name=edge,class=authored,min=0,unit=m"`
	Falloff float32 `god3:"id=6,name=falloff,class=authored,min=0,unit=1/m"`
	// Noise breaks it up in clouds of NoiseSize, which Wind carries along.
	Noise     float32    `god3:"id=7,name=noise,class=authored,min=0,max=1"`
	NoiseSize float32    `god3:"id=8,name=noise_size,class=authored,min=0,unit=m"`
	Wind      mgl32.Vec3 `god3:"id=9,name=wind,class=authored,unit=m/s"`
}

// DefaultSceneFogVolume is a new SceneFogVolume: a patch of mist of ten
// metres.
func DefaultSceneFogVolume() SceneFogVolume {
	return SceneFogVolume{Size: mgl32.Vec3{10, 3, 10}, Color: mgl32.Vec3{.9, .9, .9}, Density: .08, Edge: 1.5, Noise: .6, NoiseSize: 4, Wind: mgl32.Vec3{.2, 0, .1}}
}

// SceneAir gives the world a physically based atmosphere, [weather.Air].
//
//god3:component name=gfx.air id=31 version=1
type SceneAir struct {
	// Density is 1 for the Earth's air. Haze is 1 for a clear day.
	Density float32 `god3:"id=1,name=density,class=authored,min=0,max=1000"`
	Haze    float32 `god3:"id=2,name=haze,class=authored,min=0,max=1000"`
	// Scale is how many metres of air a metre of the world stands for.
	Scale float32 `god3:"id=3,name=scale,class=authored,min=0"`
	// Round places the planet's centre at the entity. Otherwise the
	// entity's height is that of the sea.
	Round bool `god3:"id=4,name=round,class=authored"`
	// Radius is that of the planet and Thickness of the air on it. For
	// both, and for the colours below, 0 is the Earth's.
	Radius    float32 `god3:"id=5,name=radius,class=authored,min=0,unit=km"`
	Thickness float32 `god3:"id=6,name=thickness,class=authored,min=0,unit=km"`
	// Rayleigh is what the air scatters per kilometre, which makes the
	// sky's colour, and Ozone what it swallows.
	Rayleigh mgl32.Vec3 `god3:"id=7,name=rayleigh,class=authored,min=0,unit=1/km"`
	Ozone    mgl32.Vec3 `god3:"id=8,name=ozone,class=authored,min=0,unit=1/km"`
	// Ground is the share of the light that the planet reflects.
	Ground mgl32.Vec3 `god3:"id=9,name=ground,class=authored,min=0,max=1,colour"`
	// SunRadius is half the width of the sun's disc. 0 hides it.
	SunRadius float32 `god3:"id=10,name=sun_radius,class=authored,min=0,max=0.5,unit=rad"`
}

// DefaultSceneAir is a new SceneAir: the Earth's on a clear day.
func DefaultSceneAir() SceneAir {
	return SceneAir{Density: 1, Haze: 1, Scale: 1, SunRadius: .00465}
}

// SceneAurora draws an [weather.Aurora]. The entity's local -Z points to the nearer
// magnetic pole.
//
//god3:component name=gfx.aurora id=32 version=1
type SceneAurora struct {
	Strength float32 `god3:"id=1,name=strength,class=authored,min=0"`
	// Distance is how far towards the pole the curtains hang, in kilometres.
	Distance float32 `god3:"id=2,name=distance,class=authored,unit=km"`
	// Color is that of the curtains, Crown of their tops and Fringe of the
	// lower edge. All 0 is green, red and pink.
	Color  mgl32.Vec3 `god3:"id=3,name=color,class=authored,min=0,colour"`
	Crown  mgl32.Vec3 `god3:"id=4,name=crown,class=authored,min=0,colour"`
	Fringe mgl32.Vec3 `god3:"id=5,name=fringe,class=authored,min=0,colour"`
	// Speed is that of its motion: 1 is a lively one.
	Speed float32 `god3:"id=6,name=speed,class=authored,min=0"`
}

// DefaultSceneAurora is a new SceneAurora: a bright one toward the pole.
func DefaultSceneAurora() SceneAurora { return SceneAurora{Strength: 1, Distance: 170, Speed: 1} }

// SceneSkyOptics draws rainbows and ice halos, [weather.Optics].
//
//god3:component name=gfx.sky_optics id=33 version=1
type SceneSkyOptics struct {
	// Rainbow and Halo are strengths; 1 is natural.
	Rainbow float32 `god3:"id=1,name=rainbow,class=authored,min=0"`
	Halo    float32 `god3:"id=2,name=halo,class=authored,min=0"`
	// Rain and Ice are how much of each is in the air all around, beside
	// that of a gfx.clouds.
	Rain float32 `god3:"id=3,name=rain,class=authored,min=0,max=1"`
	Ice  float32 `god3:"id=4,name=ice,class=authored,min=0,max=1"`
}

// DefaultSceneSkyOptics is a new SceneSkyOptics: natural ones where a
// gfx.clouds has rain or ice.
func DefaultSceneSkyOptics() SceneSkyOptics { return SceneSkyOptics{Rainbow: 1, Halo: 1} }

// SceneClouds fills the sky with painted clouds, a [weather.CloudCover] around the
// entity. Their flat bottoms are at the entity's height, or at 1200 metres
// when it is at 0.
//
//god3:component name=gfx.clouds id=34 version=1
type SceneClouds struct {
	// Map is a texture of the weather seen from above, north up: red is
	// coverage, green the type, blue the height and alpha the rain, as in
	// [weather.CloudTexel]. Its numbers are used as they are, so import it as data
	// and not as colour.
	Map uuid.UUID `god3:"id=1,name=map,class=authored,ref=asset:texture"`
	// Size is how much of the world the map covers, east to west.
	Size float32 `god3:"id=2,name=size,class=authored,min=0,unit=m"`
	// Repeat tiles the map. Otherwise the sky around it is clear.
	Repeat bool `god3:"id=3,name=repeat,class=authored"`
	// Thickness is how high the tallest rise. Scale is the size of the
	// heaps, and Density their extinction. 0 is the usual.
	Thickness float32 `god3:"id=4,name=thickness,class=authored,min=0,unit=m"`
	Density   float32 `god3:"id=5,name=density,class=authored,min=0,unit=1/m"`
	Scale     float32 `god3:"id=6,name=scale,class=authored,min=0,unit=m"`
	// Wind carries them along, in x and z. Churn is how fast they billow.
	Wind  mgl32.Vec3 `god3:"id=7,name=wind,class=authored,unit=m/s"`
	Churn float32    `god3:"id=8,name=churn,class=authored,min=0,unit=m/s"`
	// Shadow is how dark their shadows are.
	Shadow float32 `god3:"id=9,name=shadow,class=authored,min=0,max=1"`
	// Distance is how far away they are drawn.
	Distance float32 `god3:"id=10,name=distance,class=authored,min=0,unit=m"`
}

// DefaultSceneClouds is a new SceneClouds, without a map yet.
func DefaultSceneClouds() SceneClouds {
	return SceneClouds{Size: 32000, Repeat: true, Wind: mgl32.Vec3{8, 0, 3}, Churn: 1.5, Shadow: 1, Distance: 60000}
}
