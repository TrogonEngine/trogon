// Appended to the scene textures in group 2 only for reflected volumes.
#include "plume_data.wgsl"
@group(2) @binding(4) var<uniform> plumes: Plumes;
@group(2) @binding(5) var<storage, read> plume_pool: array<u32>;
@group(2) @binding(6) var<storage, read> plume_light: array<u32>;
