package weather

import "github.com/go-gl/mathgl/mgl32"

// Sky is a procedural sky: a gradient from the ground through the horizon
// to the zenith, in linear HDR colours. It lights the scene as the
// environment (IBL) and is drawn behind it.
type Sky struct {
	Zenith, Horizon, Ground mgl32.Vec3
}

// Daylight adds a sun disc to a procedural sky and aerial perspective to
// opaque geometry. Both are optional. Units are metres and radians.
type Daylight struct {
	// Night blends the procedural sky, sea and clouds into moonlight
	// (0 to 1). At night the directional light supplies the moon.
	Night           float32
	StarAngle       float32 // rotation of the star field, in radians
	SunRadius       float32 // angular radius, zero keeps the ordinary sky
	Haze            float32 // extinction per metre, zero disables aerial perspective
	Start, Distance float32 // clear foreground and optional full horizon fade
}
