// Takes light from the probes of an earlier grid into a new one. The plan has
// a header of eight words, then one word per new probe: the source probe plus
// one, or zero for none. The high bit marks a probe at the same place of the
// same grid spacing, whose view of the walls holds too.
@group(0) @binding(0) var<storage,read> plan: array<u32>;
@group(0) @binding(1) var<storage,read> before: array<vec4<f32>>;
@group(0) @binding(2) var<storage,read_write> probes: array<vec4<f32>>;

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.x;
    let count = plan[1];
    if (i >= count) { return; }
    let word = plan[8u + i];
    if (word == 0u) { return; }
    let from_count = plan[0];
    let k = (word & 0x7fffffffu) - 1u;
    for (var j = 0u; j < 3u; j++) { probes[3u*i + j] = before[3u*k + j]; }
    let history = 3u*(count + i);
    let old = 3u*(from_count + k);
    if ((word >> 31u) != 0u) {
        for (var j = 0u; j < 3u; j++) { probes[history + j] = before[old + j]; }
        probes[6u*count + i] = before[6u*from_count + k];
    } else {
        // Only whether the probe has light at all.
        let row = probes[history + 1u];
        probes[history + 1u] = vec4<f32>(row.xyz, before[old + 1u].w);
    }
    if (plan[4] != 0u) {
        for (var j = 0u; j < 4u; j++) { probes[plan[3] + 4u*i + j] = before[plan[2] + 4u*k + j]; }
    }
}
