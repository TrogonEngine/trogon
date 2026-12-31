#include "types.wgsl"

// One row per dirty, unmasked sun or local projection. Each group owns
// one large batch or one compacted list. Rows never share output slots.
struct CasterLayers {
    strides: vec4<u32>, // instances per row, draws per row, indirect base enabled, large batches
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
    // With packed geometry, the large jobs at the end of the table
    // carry offsets into the common mesh. Otherwise the offset is zero.
    let large_offset = layers.strides.y - layers.strides.w;
    let job = caster_blocks[select(group_id.x, group_id.x + large_offset, group_id.x < layers.strides.w)];
    let row = group_id.y;
    let view = layers.views[row];
    // Additional groups compact small rigid shadow draws into a count
    // word and a sequence of indexed arguments. Original packed slots
    // remain addressable through firstInstance. No readback is needed.
    if (group_id.x >= layers.strides.w) {
        if (lane == 0u) { atomicStore(&shadow_count, 0u); }
        workgroupBarrier();
        let start = (row * layers.strides.y + job.span.z) * 5u;
        // Keep one count for this projection. The workgroup synchronizes
        // once after all strides, without a separate clear or CPU readback.
        for (var i = lane; i < job.span.y; i += 256u) {
            let rigid = caster_blocks[job.span.x + i];
            let sphere = bitcast<vec4<f32>>(rigid.span);
            if (!caster_too_far(sphere, view.reach) && caster_visible(sphere, false, view.view_proj)) {
                let offset = start + 1u + atomicAdd(&shadow_count, 1u) * 5u;
                atomicStore(&caster_args[offset], rigid.draw.x);
                atomicStore(&caster_args[offset+1u], 1u);
                atomicStore(&caster_args[offset+2u], rigid.draw.y);
                atomicStore(&caster_args[offset+3u], rigid.draw.z);
                atomicStore(&caster_args[offset+4u], rigid.draw.w);
            }
        }
        workgroupBarrier();
        if (lane == 0u) {
            atomicStore(&caster_args[start], atomicLoad(&shadow_count));
        }
        return;
    }
    let base = row * layers.strides.x + job.draw.z;
    shadow_batch(job, lane, view.view_proj, view.reach, base,
                 row * layers.strides.y + job.span.w, base * layers.strides.z);
}
