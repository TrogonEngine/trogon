// One row per light projection or primary camera. Both entry points
// preserve the original index order, including a short final block.
@group(0) @binding(0) var<storage, read> range_input: array<vec4<f32>>;
@group(0) @binding(1) var<storage, read_write> range_args: array<u32>;

fn range_in_view(row: u32, base: u32, index: u32) -> u32 {
    let at = u32(range_input[0].y) + index * 2u;
    let c = range_input[at];
    let h = range_input[at+1u];
    let model = mat4x4<f32>(range_input[base], range_input[base+1u],
                              range_input[base+2u], range_input[base+3u]);
    let info = range_input[base+4u];
    // Absolute columns bound all transformed corners, including shear.
    let center = (model * vec4<f32>(c.xyz, 1.0)).xyz;
    let extent = abs(model[0].xyz) * h.x + abs(model[1].xyz) * h.y + abs(model[2].xyz) * h.z;
    let half_size = extent + vec3<f32>(info.y) + 1e-5 * (vec3<f32>(1.0) + abs(center) + extent);
    var visible = 1u;
    // The same side and far planes as casterPlanes. Retain uncertain
    // boundaries, including objects behind the near plane (depth clamp).
    for (var j = 0u; j < 5u; j++) {
        let p = range_input[1u + row * 5u + j];
        let radius = dot(abs(p.xyz), half_size);
        let pad = 1e-5 * (abs(p.w) + dot(abs(p.xyz), abs(center)) + radius);
        if (dot(p.xyz, center) + p.w < -radius - pad) {
            visible = 0u;
            break;
        }
    }
    return visible;
}

@compute @workgroup_size(64)
fn cs_ranges(@builtin(global_invocation_id) id: vec3<u32>) {
    let count = u32(range_input[0].x);
    if (id.x >= count) { return; }
    let at = u32(range_input[0].y) + id.x * 2u;
    let c = range_input[at];
    let h = range_input[at+1u];
    let base = u32(range_input[0].z) + 6u * u32(c.w);
    let info = range_input[base+4u];
    let visible = range_in_view(id.y, base, id.x);
    let dst = 5u * (id.y * count + id.x);
    range_args[dst] = u32(h.w);
    range_args[dst+1u] = visible;
    // Zero bases select the original per-mesh buffers. A shared range
    // addresses all three streams without changing the Vulkan bindings.
    let local_index = (id.x - u32(info.x)) * u32(range_input[0].w);
    range_args[dst+2u] = bitcast<u32>(info.z) + local_index;
    range_args[dst+3u] = bitcast<u32>(info.w);
    range_args[dst+4u] = bitcast<u32>(range_input[base+5u].x);
}

// Each workgroup owns one model in one view. A separate count word
// precedes its commands. No global counter or reset dispatch is needed.
var<workgroup> kept: array<u32, 1024>;
var<workgroup> prefixes: array<u32, 64>;

@compute @workgroup_size(64)
fn cs_compact_ranges(@builtin(workgroup_id) group: vec3<u32>,
                     @builtin(local_invocation_index) lane: u32) {
    let base = u32(range_input[0].z) + 6u * group.x;
    let info = range_input[base+4u];
    let mesh = bitcast<vec4<u32>>(range_input[base+5u]);
    let n = mesh.y;
    let start = (group.y * u32(range_input[0].x) + mesh.w) * 5u;
    for (var i = lane; i < n; i += 64u) {
        kept[i] = range_in_view(group.y, base, u32(info.x) + i);
    }
    workgroupBarrier();

    // Prefix the run starts in source order. A run may cross lanes.
    let width = (n + 63u) / 64u;
    let lo = lane * width;
    let hi = min(lo + width, n);
    var runs = 0u;
    for (var i = lo; i < hi; i++) {
        if (kept[i] != 0u && (i == 0u || kept[i-1u] == 0u)) { runs++; }
    }
    prefixes[lane] = runs;
    workgroupBarrier();
    if (lane == 0u) {
        var count = 0u;
        for (var i = 0u; i < 64u; i++) {
            let value = prefixes[i];
            prefixes[i] = count;
            count += value;
        }
        range_args[start] = count;
    }
    workgroupBarrier();

    var dst = start + 1u + prefixes[lane] * 5u;
    let step = u32(range_input[0].w);
    for (var i = lo; i < hi; i++) {
        if (kept[i] == 0u || (i > 0u && kept[i-1u] != 0u)) { continue; }
        var end = i + 1u;
        while (end < n && kept[end] != 0u) { end++; }
        // A final block can be shorter than step.
        range_args[dst] = min(end * step, mesh.z) - i * step;
        range_args[dst+1u] = 1u;
        range_args[dst+2u] = bitcast<u32>(info.z) + i * step;
        range_args[dst+3u] = bitcast<u32>(info.w);
        range_args[dst+4u] = mesh.x;
        dst += 5u;
    }
}
