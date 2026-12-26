package gfx

import "github.com/go-gl/mathgl/mgl32"

// Climate describes accumulated surface coverage and the camera's water
// medium. Coverage and Submerged are fractions, Absorption is per metre.
type Climate struct {
	Wetness, Snow, Puddles float32
	// PuddleReflections controls reflections in standing water [0,1].
	// Near WaterLevel, ReflectInWater instances also supply offscreen hits.
	// Zero uses only the environment.
	PuddleReflections float32
	// Rain is the current precipitation intensity [0,1]. It drives
	// short-lived ripple normals separately from standing water.
	Rain                  float32
	Submerged, WaterLevel float32
	Absorption, Inscatter mgl32.Vec3
	Caustics, Seconds     float32
}
