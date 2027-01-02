package gfx

// RayGeometry describes non-indexed triangles. Each three consecutive
// object-space vertices form one primitive, in ray-query primitive order.
type RayGeometry struct {
	Vertices [][3]float32
	// Alternatively supply a previously written storage buffer with a
	// float3 position at the start of each 16-byte record.
	VertexBuffer             BufferID
	FirstVertex, VertexCount uint32
}

// RayInstance places a geometry in world space using a row-major affine
// transform. CustomData is the 24-bit instance value returned by a hit.
type RayInstance struct {
	Geometry   uint32
	Transform  [12]float32
	CustomData uint32
}

// RayQueryDevice is an optional device extension for native triangle
// traversal. CreateRayLayout returns a compute layout with one acceleration
// structure at binding zero. CreateRayGroup builds a complete scene, consumes
// input synchronously and returns a group that owns all required resources.
// The caller releases both handles through the normal Device API.
type RayQueryDevice interface {
	CreateRayLayout() (BindGroupLayoutID, error)
	CreateRayGroup(layout BindGroupLayoutID, geometry []RayGeometry, instances []RayInstance) (BindGroupID, error)
}

// IncrementalRayQueryDevice can derive an independent scene from a live
// ray group. reuse is either nil (all new) or parallel to geometry. Zero
// requests a new build. A nonzero entry names a geometry slot in previous,
// counting from one. Leave its vertices empty to share the old geometry,
// or supply updated positions in the same primitive order to request a
// refit. Inputs are consumed before return. The caller may release either
// group independently, including immediately after creation.
type IncrementalRayQueryDevice interface {
	RayQueryDevice
	CreateRayGroupCached(layout BindGroupLayoutID, geometry []RayGeometry, instances []RayInstance, previous BindGroupID, reuse []uint32) (BindGroupID, error)
}
