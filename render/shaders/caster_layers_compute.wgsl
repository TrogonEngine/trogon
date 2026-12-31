#include "types.wgsl"

// One row per dirty, unmasked sun or local projection. Each group owns
// one complete draw. No counters or output slots are shared across rows.
struct CasterLayers {
    strides: vec4<u32>, // instances per row, draws per row, indirect base enabled
    views: array<ShadowPass, 84>,
};

@group(0) @binding(0) var<uniform> layers: CasterLayers;
@group(0) @binding(1) var<storage, read> caster_blocks: array<CasterBlock>;
@group(0) @binding(2) var<storage, read> caster_bounds: array<vec4<f32>>;
@group(0) @binding(3) var<storage, read> caster_source: array<u32>;
@group(0) @binding(4) var<storage, read_write> caster_output: array<u32>;
@group(0) @binding(5) var<storage, read_write> caster_args: array<atomic<u32>>;

#include "caster_common.wgsl"

@compute @workgroup_size(256)
fn cs_shadow_layers(@builtin(workgroup_id) group_id: vec3<u32>,
                    @builtin(local_invocation_index) lane: u32) {
    let job = caster_blocks[group_id.x];
    let row = group_id.y;
    let view = layers.views[row];
    let base = row * layers.strides.x + job.draw.z;
    shadow_batch(job, lane, view.view_proj, view.reach, base,
                 row * layers.strides.y + job.span.w, base * layers.strides.z);
}
