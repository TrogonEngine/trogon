// Shadow maps of this view's local lights, for the volume light grids.
#include "types.wgsl"
@group(1) @binding(0) var<uniform> frame: Frame;
@group(1) @binding(1) var fog_shadows: texture_depth_2d_array;
@group(1) @binding(2) var fog_compare: sampler_comparison;
@group(1) @binding(3) var<uniform> fog_pages: ShadowTable;
@group(1) @binding(4) var<storage,read_write> fire_lights: array<Light>;
@group(1) @binding(5) var<storage,read_write> ltc_table: array<vec4<u32>>;
