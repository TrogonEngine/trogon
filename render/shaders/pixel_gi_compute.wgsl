// Bind group 1 of the filter stages of per-pixel indirect light.
@group(1) @binding(0) var<storage, read_write> pg_data: array<u32>;
@group(1) @binding(1) var pg_depth: texture_depth_2d;
@group(1) @binding(2) var pg_velocity: texture_2d<f32>;
