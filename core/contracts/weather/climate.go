package weather

import "github.com/go-gl/mathgl/mgl32"

// WaterMedium overrides the water portion of the environment for one
// camera. Active also distinguishes a dry camera from an unset override.
type WaterMedium struct {
	Active                bool
	Profile               mgl32.Vec4 // local water height slope and quadratic terms along X and Z
	Submerged, Level      float32
	Absorption, Inscatter mgl32.Vec3
	Caustics              float32
}

// Apply retains weather, simulation time and standing-water settings.
func (m WaterMedium) Apply(c Climate) Climate {
	if m.Active {
		c.Submerged, c.WaterLevel = m.Submerged, m.Level
		c.WaterProfile = m.Profile
		c.Absorption, c.Inscatter, c.Caustics = m.Absorption, m.Inscatter, m.Caustics
	}
	return c
}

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
	WaterProfile          mgl32.Vec4 // XZ slopes and quadratic terms within the camera waterline
	Absorption, Inscatter mgl32.Vec3
	Caustics, Seconds     float32
}
