// Bind group 0 of the simulation of a smoke volume (smoke_volume.go). A voxel
// is six half floats: velocity in metres a second, density, heat and fuel.
struct PlumeSmoke {
    grid: vec4<u32>,   // side, sources, where the points and the index go in the pool
    motion: vec4<u32>, // x displacement buffer in the grid pool, zero if disabled
    step: vec4<f32>,   // seconds, voxels in a metre, clock, turbulence
    wind: vec4<f32>,   // w how fast density fades
    cool: vec4<f32>,   // x how fast heat fades, y and z 1/density and 1/heat, w solids enabled
    source: array<vec4<f32>, 8>, // centre in voxels and 1/radius
    rates: array<vec4<f32>, 8>,  // density, heat, updraft, fuel
};
@group(0) @binding(0) var<uniform> smoke: PlumeSmoke;
@group(0) @binding(1) var<storage, read> smoke_old: array<vec4<u32>>;
@group(0) @binding(2) var<storage, read_write> smoke_moved: array<vec4<u32>>;
@group(0) @binding(3) var<storage, read_write> smoke_new: array<vec4<u32>>;
@group(0) @binding(4) var<storage, read_write> smoke_push: array<vec2<f32>>; // pressure and divergence
@group(0) @binding(5) var<storage, read_write> smoke_pool: array<u32>;
@group(0) @binding(6) var<storage, read> smoke_wall: array<vec2<u32>>; // half velocity xyz, signed distance
