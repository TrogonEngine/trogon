package gi

import "math"

// Sky is the renderer's procedural sky (weather.Sky): a gradient from the
// ground through the horizon to the zenith, in linear HDR radiance. A
// zero Sky gives no light.
type Sky struct{ Zenith, Horizon, Ground [3]float32 }

// Radiance returns the sky's radiance towards unit direction dir, the
// same gradient as the renderer's sky (env.wgsl): above the horizon it
// blends to the zenith by the square root of dir's height; below, it
// reaches the ground colour a quarter of the way down.
func (s Sky) Radiance(dir [3]float32) [3]float32 {
	h := dir[1]
	if h >= 0 {
		return mix(s.Horizon, s.Zenith, sqrt32(h))
	}
	return mix(s.Horizon, s.Ground, sqrt32(min(-h*4, 1)))
}

// mix blends a to b by t, as WGSL's mix does.
func mix(a, b vec3, t float32) vec3 {
	return vec3{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

// DefaultSunAngle is the sun's angular diameter when [Sun.Angle] is 0,
// about half a degree, as gfx.DefaultSunAngle.
const DefaultSunAngle = 0.0093

// Sun is the directional light. Direction is the way the light travels
// and need not be unit length. Color is what a white diffuse surface
// facing the sun reflects; a zero Color means no sun. Angle is the sun's
// angular diameter in radians, which softens its shadows: 0 means
// [DefaultSunAngle], below 0 the sun is a point and shadows are hard.
type Sun struct {
	Direction, Color [3]float32
	Angle            float32
}

// PointLight is a point light. Color is the light's colour times its
// intensity. It fades with the renderer's windowed inverse square: at
// distance d it lights as Color·w²/d², with w = clamp(1 - (d²/r²)², 0, 1)
// and r = Range. A Range of 0 means the distance where the light falls to
// 1% of a unit light, as in the renderer: sqrt(100·max(Color)).
type PointLight struct {
	Position, Color [3]float32
	Range           float32
}

// Scene is what [Bake] lights: a triangle mesh, its materials, and the
// lights.
type Scene struct {
	// Positions are the mesh's vertices.
	Positions [][3]float32
	// Triangles index Positions; a triangle's front face winds
	// counter-clockwise.
	Triangles [][3]uint32
	// Albedo is each triangle's diffuse colour, linear.
	Albedo [][3]float32
	// Emissive is each triangle's emitted radiance, linear. It may be
	// nil.
	Emissive [][3]float32
	// Sky lights the scene where rays escape it. SkyIntensity scales
	// it; 0 means 1. Pass the environment's intensity here: the volume
	// is not scaled again at run time.
	Sky          Sky
	SkyIntensity float32
	// Sun is the directional light.
	Sun Sun
	// Lights are the point lights.
	Lights []PointLight
}

// lightRange returns a point light's range: Range, or where it falls to
// 1% of a unit light.
func lightRange(l *PointLight) float32 {
	if l.Range > 0 {
		return l.Range
	}
	return float32(math.Sqrt(float64(max(maxComp(l.Color), 0) * 100)))
}
