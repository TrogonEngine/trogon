package gfx

import "github.com/go-gl/mathgl/mgl32"

// TraceRay tests Origin + t*Direction over [Min,Max]. Direction must
// be nonzero and all components finite, with 0 <= Min < Max.
type TraceRay struct {
	Origin, Direction mgl32.Vec3
	Min, Max          float32
}

// RayHit identifies a triangle in a native ray group. Instance is the
// index in the input placement list. Primitive is local to the geometry.
// T is a distance for a unit direction. A miss has Hit false and Instance -1.
type RayHit struct {
	Hit                   bool
	Instance              int32
	CustomData, Primitive uint32
	T                     float32
}

// RayPipelineDevice optionally dispatches a dedicated closest-hit pipeline
// against a live group. TraceRays waits for completion and returns results in
// input order. Support is independent of the inline query shader path.
type RayPipelineDevice interface {
	RayQueryDevice
	SupportsRayPipeline() bool
	TraceRays(group BindGroupID, rays []TraceRay) ([]RayHit, error)
}
