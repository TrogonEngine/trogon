// Shared sparse pool and light grid for reflected and reference rays.
#include "plume_data.wgsl"
@group(2) @binding(0) var<uniform> plumes: Plumes;
@group(2) @binding(1) var<storage, read> plume_pool: array<u32>;
@group(2) @binding(2) var<storage, read> plume_light: array<u32>;
