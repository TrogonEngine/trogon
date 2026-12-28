package weather

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// FogShape is the outline of a [FogVolume].
type FogShape uint8

// Fog shapes. Each fills the unit cube around the origin, which the
// volume's transform places.
const (
	FogBox      FogShape = iota
	FogSphere            // an ellipsoid when scaled unevenly
	FogCylinder          // upright, along Y
	NumFogShapes
)

// MaxFogVolumes bounds the volumes one view draws, nearest first.
const MaxFogVolumes = 128

// FogVolume is a patch of fog, smoke or dust: mist in a hollow, steam in a
// room, a dusty beam's air. The sun, the moon, the sky and local lights with
// Volumetric set light it, with their shadows. It thickens where it overlaps
// others, and blended surfaces and particles show it in front of them.
type FogVolume struct {
	Shape FogShape
	// Transform places a unit cube around the shape in the world.
	Transform mgl32.Mat4
	// Density is the extinction per metre. 0.05 hides about two thirds of
	// what is 20 metres of it away.
	Density float32
	// Color is the share of the light it scatters, 0 to 1: near white for
	// mist, dark for smoke.
	Color mgl32.Vec3
	// Edge is over how many metres the fog fades in from its surface.
	Edge float32
	// Falloff thins it upward from its bottom, per metre.
	Falloff float32
	// Noise breaks it up, 0 to 1, in clouds NoiseSize metres across. Offset
	// moves them, in metres: a wind's velocity times the time.
	Noise, NoiseSize float32
	Offset           mgl32.Vec3
}

// Valid reports whether v can be drawn.
func (v *FogVolume) Valid() bool {
	sum := v.Density + v.Edge + v.Falloff + v.Noise + v.NoiseSize
	for _, x := range v.Transform {
		sum += x
	}
	for i := range 3 {
		sum += v.Color[i] + v.Offset[i]
		if v.Color[i] < 0 {
			return false
		}
	}
	d := v.Transform.Mat3().Det()
	return sum-sum == 0 && v.Density >= 0 && v.Edge >= 0 && v.Falloff >= 0 && v.NoiseSize >= 0 &&
		v.Shape < NumFogShapes && math.Abs(float64(d)) > 1e-12
}

// FogVolumeSettings are how a frame draws its fog volumes.
type FogVolumeSettings struct {
	// Distance is how far from the camera they are drawn. 0 is 300 metres.
	// Detail is spread over it, most of it near the camera.
	Distance float32
	// Indoors is the share of the sky's light kept out of them, 0 to 1. The
	// lights keep their shadows independently.
	Indoors float32
	// SkyOcclusion also estimates the visible sky at each lit fog cell.
	SkyOcclusion bool
	// Anisotropy is how much they glow toward a light behind them, -0.9 to
	// 0.9. 0.3 to 0.6 suits mist.
	Anisotropy float32
}

// FogVolumeStats count the fog volumes of the last frame's views.
type FogVolumeStats struct {
	Drawn    int // summed over views
	Overflow int // left out because a view had more than [MaxFogVolumes]
}
