package weather

import "github.com/go-gl/mathgl/mgl32"

// Wind drives materials with a nonzero WindBend. Velocity is in metres per
// second. Offset is the absolute XZ coordinate of the packet origin.
type Wind struct {
	Velocity, Offset mgl32.Vec2
	Seconds, Gust    float32
	Tunnels          [4]WindTunnel
	Shelters         [4]WindShelter
}

// WindTunnel adds flow along the segment from Start to End in packet
// XZ coordinates. Flow falls smoothly to zero at Radius from the segment.
type WindTunnel struct {
	Start, End    mgl32.Vec2
	Radius, Speed float32
}

// WindShelter leaves a wake downstream of a building, ridge or wall.
// Instance selects the one-based packet instance whose transformed mesh
// bounds to use. Otherwise Center and Half specify a box in packet space.
// Strength ranges from zero (solid by default) to one (fully solid).
type WindShelter struct {
	Instance     uint32
	Center, Half mgl32.Vec3
	Strength     float32
}
