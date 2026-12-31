// Match casterPlanes and reaches. Never reject at the near plane:
// shadow depth clamping may still project such objects onto the map.
fn caster_outside(p: vec4<f32>, s: vec4<f32>) -> bool {
    return dot(p.xyz, s.xyz) + p.w < -s.w * length(p.xyz);
}

fn caster_too_far(s: vec4<f32>, light: vec4<f32>) -> bool {
    let d = s.xyz - light.xyz;
    let radius = s.w + light.w;
    return light.w > 0.0 && dot(d, d) > radius * radius;
}

fn caster_visible(s: vec4<f32>, camera: bool, vp: mat4x4<f32>) -> bool {
    let rows = transpose(vp);
    if (camera && caster_outside(rows[3] - rows[2], s)) { return false; }
    if (caster_outside(rows[3] + rows[0], s) || caster_outside(rows[3] - rows[0], s) ||
        caster_outside(rows[3] + rows[1], s) || caster_outside(rows[3] - rows[1], s) ||
        caster_outside(rows[2], s)) { return false; }
    return true;
}

fn copy_caster(dst: u32, i: u32) {
    // Only opaque or depth draws are eligible. Copy the complete
    // packed instance (including palette, morph, fade and probe fields).
    for (var w = 0u; w < 25u; w++) {
        caster_output[dst * 25u + w] = caster_source[i * 25u + w];
    }
}

// The entire batch belongs to one group. All lanes, including the unused
// tail, reach both barriers. Only the group leader writes the draw command.
var<workgroup> shadow_count: atomic<u32>;
// One entry for each possible survivor in casterBatchLimit. The group
// already needs a barrier before publishing the indirect draw count.
var<workgroup> shadow_sources: array<u32, 1024>;

fn shadow_batch(job: CasterBlock, lane: u32, vp: mat4x4<f32>, reach: vec4<f32>,
                output_base: u32, arg_slot: u32, first_instance: u32) {
    if (lane == 0u) { atomicStore(&shadow_count, 0u); }
    workgroupBarrier();
    for (var j = lane; j < job.span.y; j += 256u) {
        let i = job.span.x + j;
        let s = caster_bounds[i];
        if (!caster_too_far(s, reach) && caster_visible(s, false, vp)) {
            let dst = atomicAdd(&shadow_count, 1u);
            shadow_sources[dst] = i;
        }
    }
    workgroupBarrier();
    // Adjacent lanes copy adjacent words. A sparse page can use the
    // whole group even when only a handful of instances survived.
    let count = atomicLoad(&shadow_count);
    for (var w = lane; w < count * 25u; w += 256u) {
        let src = shadow_sources[w / 25u] * 25u + (w % 25u);
        caster_output[output_base * 25u + w] = caster_source[src];
    }
    if (lane == 0u) {
        let a = arg_slot * 5u;
        atomicStore(&caster_args[a], job.draw.x);
        atomicStore(&caster_args[a+1u], count);
        atomicStore(&caster_args[a+2u], job.draw.y);
        atomicStore(&caster_args[a+3u], job.draw.w);
        atomicStore(&caster_args[a+4u], first_instance);
    }
}
