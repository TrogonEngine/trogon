#include "types.wgsl"

// Bind group 2: one material.
@group(2) @binding(0) var<uniform> material: Material;
@group(2) @binding(1) var base_color_tex: texture_2d<f32>;
@group(2) @binding(2) var metal_rough_tex: texture_2d<f32>;
@group(2) @binding(3) var normal_tex: texture_2d<f32>;
@group(2) @binding(4) var occlusion_tex: texture_2d<f32>;
@group(2) @binding(5) var emissive_tex: texture_2d<f32>;
@group(2) @binding(6) var material_sampler: sampler;

#include "neural_sample.wgsl"
#include "virtual_sample.wgsl"
#include "layer_sampler.wgsl"

// Decode the identical trilinear footprint in every visibility pass.
fn material_alpha(uv: vec2<f32>) -> f32 {
    if (material.uv_sets.w & 16384u) != 0u { return atlas_sample(0u, uv, dpdx(uv), dpdy(uv)).a; }
    if (material.uv_sets.w & 32u)!=0u {return neural_channel(base_color_tex,material.uv_sets.y,uv).a;}
    if material.uv_sets.y!=0u {return virtual_base_color(uv).a;}
    return textureSample(base_color_tex,material_sampler,uv).a;
}
