// Appended to the scene textures in group 2 only for reflected volumes.
#include "plume_data.wgsl"
@group(2) @binding(5) var<uniform> plumes: Plumes;
@group(2) @binding(6) var<storage, read> plume_pool: array<u32>;
@group(2) @binding(7) var<storage, read> plume_light: array<u32>;

struct LiquidPrevious {
    projection: mat4x4<f32>,
    eye: vec4<f32>, // previous eye, maximum history weight
    flow: vec4<f32>, // seconds since last shown simulation
    emitters: array<mat4x4<f32>, 16>, // current lattice to previous packet
};
@group(2) @binding(8) var liquid_history: texture_2d<f32>;
@group(2) @binding(9) var<uniform> liquid_previous: LiquidPrevious;
