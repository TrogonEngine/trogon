package gfx

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// MaxHeatVolumes bounds the volumes of hot air one view draws, nearest first.
const MaxHeatVolumes = 16

// HeatVolume is a patch of hot air that bends the light passing through it: the
// shimmer over a fire, a road in the sun or an engine. What stands in front of
// it stays still, and what touches it hardly moves.
type HeatVolume struct {
	Shape weather.FogShape
	// Transform places a unit cube around the shape in the world.
	Transform mgl32.Mat4
	// Strength is how much a metre of the air bends the light. 1 is the air
	// above a fire, 0.2 that above hot asphalt.
	Strength float32
	// Size is how wide the ripples are, in metres. Zero is 0.15.
	Size float32
	// Edge is over how many metres the heat fades in from the surface.
	Edge float32
	// Falloff weakens it upward from its bottom, per metre.
	Falloff float32
	// Offset moves the ripples, in metres: the speed at which the air rises
	// times the time. They change shape as they go.
	Offset mgl32.Vec3
}

// Valid reports whether v can be drawn.
func (v *HeatVolume) Valid() bool {
	sum := v.Strength + v.Size + v.Edge + v.Falloff
	for _, x := range v.Transform {
		sum += x
	}
	sum += v.Offset[0] + v.Offset[1] + v.Offset[2]
	return sum-sum == 0 && v.Strength >= 0 && v.Size >= 0 && v.Edge >= 0 && v.Falloff >= 0 &&
		v.Shape < weather.NumFogShapes && math.Abs(float64(v.Transform.Mat3().Det())) > 1e-12
}
