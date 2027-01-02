package gfx

import "github.com/go-gl/mathgl/mgl32"

// MaxEmitterParticles is the shared admission limit per effect.
const MaxEmitterParticles = 4096

// ParticleCollider is a world-space solid. Radius selects a sphere.
// Otherwise Half gives the half dimensions of a box. Zero is unused.
type ParticleCollider struct {
	Center, Half mgl32.Vec3
	Radius       float32
}

// ParticleImpact spawns at most one sprite per parent slot on its
// first world collision. Only the first Limit slots can spawn. Zero
// disables the effect. Lifetime is in ticks. Children cannot emit.
type ParticleImpact struct {
	Limit, Lifetime, Look uint32
	Speed                 float32
	Jitter, Acceleration  mgl32.Vec3
	Start, End            mgl32.Vec2
	Color                 mgl32.Vec4
}

// GPUEmitter is evaluated directly from the packet clock. A slot is a
// particle or a segment of a continuous ribbon. No per-particle state
// crosses the host boundary. Lifetime and StartTick use 60 Hz ticks.
type GPUEmitter struct {
	Seed, Count, Lifetime                          uint32 // 1..MaxEmitterParticles particles per emitter
	StartTick                                      uint64
	Burst                                          bool // one event at StartTick instead of repeating births
	Origin, Spread, Velocity, Jitter, Acceleration mgl32.Vec3
	Start, End                                     mgl32.Vec2 // half extents
	Color                                          mgl32.Vec4
	Look                                           uint32 // one-based FramePacket.Looks
	// Trilinear acceleration field. Corner bits select +X, +Y, +Z.
	Field     [8]mgl32.Vec3
	FieldSize float32
	// SmokeDrag scales velocity from the current simulated field. Zero
	// disables coupling. SmokeVolume zero selects Renderer.StepSmoke.
	SmokeDrag   float32
	SmokeVolume VolumeID
	// Reflect intersections with the opaque scene in camera depth.
	DepthCollision bool
	// WorldCollision fills free collider slots with nearby opaque mesh
	// bounds. Explicit boxes and spheres also work without scene instances.
	WorldCollision bool
	Colliders      [8]ParticleCollider
	Impact         ParticleImpact
	// ExactSort merges marked alpha sprites into one back-to-front draw.
	// Marked sprites must share their shader, lighting mode, blend and texture.
	ExactSort    bool
	Restitution  float32
	TrailSeconds float32
	Ribbon       bool
	// RibbonPixels sets projected chord error in pixels. Zero uses
	// exactly the admitted count. Positive values use arc-length UVs.
	RibbonPixels float32
	// Mesh uses a rigid mesh in place of sprites. Each nonzero entry in
	// Submaterials overrides Material for that submesh (up to eight).
	Mesh         MeshID
	Material     MaterialID
	Submaterials [8]MaterialID
	// MeshBasis supplies the initial linear transform, zero means identity.
	// AngularVelocity is a world-space rotation vector in radians per second.
	MeshBasis       mgl32.Mat3
	AngularVelocity mgl32.Vec3
	PreserveOpacity bool
	// Reduce count beyond half this distance. Zero disables distance LOD.
	Distance float32
	// Maximum fraction of the particle budget, zero means the full count.
	Significance float32
}
