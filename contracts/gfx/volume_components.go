package gfx

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// SceneVolume draws smoke, fire or a cloud from a baked OpenVDB file or
// sequence, at the entity's transform. It needs no mesh.
//
//god3:component name=gfx.volume id=35 version=1
type SceneVolume struct {
	// Volume names the clip. The game says what each name stands for
	// (scenerender.Config.Volume).
	Volume uuid.UUID `god3:"id=1,name=volume,class=authored"`
	// Playing moves a sequence with the game's time.
	Playing bool `god3:"id=2,name=playing,class=authored"`
	// Loop starts over at the end. Otherwise the last frame stays.
	Loop bool `god3:"id=3,name=loop,class=authored"`
	// Speed multiplies time.
	Speed float32 `god3:"id=4,name=speed,class=authored,min=0,max=16"`
	// Start is where in the sequence it begins. A change jumps there.
	Start float32 `god3:"id=5,name=start,class=authored,min=0,unit=s"`
	// Density is how much light a density of 1 takes from a ray over a
	// metre, as an extinction coefficient.
	Density float32 `god3:"id=6,name=density,class=authored,min=0"`
	// Albedo is the share of that light it scatters: near 1 for steam, .2
	// for soot.
	Albedo mgl32.Vec3 `god3:"id=7,name=albedo,class=authored,min=0,max=1,colour"`
	// Anisotropy is how much it scatters forward.
	Anisotropy float32 `god3:"id=8,name=anisotropy,class=authored,min=-0.9,max=0.9"`
	// Emission is the light that a metre of the emission grid at 1 gives off.
	Emission mgl32.Vec3 `god3:"id=9,name=emission,class=authored,min=0,colour"`
	// Kelvin is the heat of the temperature grid at 1. It sets the colour of
	// the flame.
	Kelvin float32 `god3:"id=10,name=kelvin,class=authored,min=0,max=20000"`
	// Glow is the light that a metre at 1500 K gives off.
	Glow float32 `god3:"id=11,name=glow,class=authored,min=0"`
}

// DefaultSceneVolume is a new SceneVolume: grey smoke that plays in a loop,
// with an orange flame where the file has emission.
func DefaultSceneVolume() SceneVolume {
	return SceneVolume{Playing: true, Loop: true, Speed: 1, Density: 2, Albedo: mgl32.Vec3{.7, .7, .7}, Emission: mgl32.Vec3{8, 2.6, .6}}
}
