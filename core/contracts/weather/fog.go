package weather

import "github.com/go-gl/mathgl/mgl32"

// Fog is exponential height fog: Density at Height, thinning by a factor of
// e every 1/Falloff metres above it and thickening below. It covers the
// scene, the background and the particles alike. A zero Density is no fog.
type Fog struct {
	Color   mgl32.Vec3 // linear RGB radiance of fog too thick to see through
	Density float32    // extinction per metre at Height
	Falloff float32    // per metre; 0 is the same density everywhere
	Height  float32    // world Y
	Start   float32    // metres from the camera that stay clear
	// MaxOpacity is the most the fog covers. 0 means 1.
	MaxOpacity float32
	// Sun is how much of the sun's colour the fog scatters to a camera that
	// looks towards it, from 0 to 1.
	Sun float32
}

// VolumetricFog is a world-space medium integrated up to scene depth.
// Colours are linear. The zero value disables fog.
type VolumetricFog struct {
	// SunShafts adds linear RGB scattering along sunlit segments inside
	// the sun shadow cascades. Zero disables the extra directional light.
	SunShafts mgl32.Vec3
	// SunShaftDistance fades shafts out by this view depth in metres.
	// Zero uses the last shadow cascade. The rest of the fog is unaffected.
	SunShaftDistance float32
	// GroundBounce approximates diffuse reflected light near the fog base.
	GroundBounce          mgl32.Vec3
	Density               float32    // extinction per world unit at and below BaseHeight
	Color                 mgl32.Vec3 // ambient in-scattering
	BaseHeight, Falloff   float32    // density above the base decays exponentially per unit
	Start, Distance       float32    // clear foreground and maximum integration distance (default 200)
	Sun, Anisotropy       float32    // directional scattering strength and asymmetry (-0.9 to 0.9)
	NoiseScale, Variation float32    // noise cells per world unit, amount (0 to 1)
	Offset                mgl32.Vec3 // wind and floating-origin compensation in world units
	Steps                 int        // 0 selects 12, limited to 1..48
}
