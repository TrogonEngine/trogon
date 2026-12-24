package gfx

import "github.com/go-gl/mathgl/mgl32"

// GPUEmitter is evaluated directly from the packet clock. A slot is a
// particle or a segment of a continuous ribbon. No per-particle state
// crosses the host boundary. Lifetime and StartTick use 60 Hz ticks.
type GPUEmitter struct {
	Seed, Count, Lifetime                          uint32 // 1..256 particles per emitter
	StartTick                                      uint64
	Burst                                          bool // one event at StartTick instead of repeating births
	Origin, Spread, Velocity, Jitter, Acceleration mgl32.Vec3
	Start, End                                     mgl32.Vec2 // half extents
	Color                                          mgl32.Vec4
	Look                                           uint32 // one-based FramePacket.Looks
	// Trilinear acceleration field. Corner bits select +X, +Y, +Z.
	Field     [8]mgl32.Vec3
	FieldSize float32
	// Reflect intersections with the opaque scene in camera depth.
	DepthCollision bool
	Restitution    float32
	TrailSeconds   float32
	Ribbon         bool
	// Mesh uses a rigid mesh and alpha blended material in place of sprites.
	Mesh     MeshID
	Material MaterialID
	// Reduce count beyond half this distance. Zero disables distance LOD.
	Distance float32
	// Maximum fraction of the particle budget, zero means the full count.
	Significance float32
}
