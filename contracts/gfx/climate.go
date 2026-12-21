package gfx

import "github.com/go-gl/mathgl/mgl32"

// Climate describes accumulated surface coverage and the camera's water
// medium. Coverage and Submerged are fractions, Absorption is per metre.
type Climate struct {
	Wetness, Snow, Puddles float32
	Submerged, WaterLevel  float32
	Absorption, Inscatter  mgl32.Vec3
	Caustics, Seconds      float32
}
