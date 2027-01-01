// The first record gives the box count, caster group count and first box.
// Each cached projection contributes four side planes, a far plane and a light sphere.
// The remaining pairs are old and new world-space boxes, center/radius then extent.
@group(0) @binding(0) var<storage, read> page_input: array<vec4<f32>>;
@group(0) @binding(1) var<storage, read_write> page_args: array<vec4<u32>>;
var<workgroup> page_hits: array<u32, 64>;

fn page_intersects(first: u32, bound: vec4<f32>, half_size: vec3<f32>) -> bool {
    let center = bound.xyz;
    let light = page_input[first + 5u];
    // Mirror shadowBox.inReach. Zero disables the test for unknown
    // bounds and for directional lights.
    if (light.w > 0.0 && bound.w > 0.0) {
        let delta = center - light.xyz;
        let r = light.w + bound.w;
        let padded = r + 1e-5 * (1.0 + r + abs(center.x) + abs(center.y) + abs(center.z));
        if (dot(delta, delta) > padded * padded) {
            return false;
        }
    }
    for (var j = 0u; j < 5u; j++) {
        let p = page_input[first + j];
        let radius = dot(abs(p.xyz), half_size);
        // Accept uncertain edges even if dot products have been fused.
        let tolerance = 1e-6 * (abs(p.w) + dot(abs(p.xyz), abs(center)) + radius);
        if (dot(p.xyz, center) + p.w < -radius - tolerance) {
            return false;
        }
    }
    return true;
}

// One workgroup owns both commands for a page. A clean page must neither
// clear the old depth nor append any instances after the draw counts reset.
@compute @workgroup_size(64)
fn cs_pages(@builtin(workgroup_id) group: vec3<u32>,
            @builtin(local_invocation_index) lane: u32) {
    let config = page_input[0];
    let first = 1u + 6u * group.x;
    var hit = 0u;
    for (var i = lane; i < u32(config.x); i += 64u) {
        let at = u32(config.z) + 2u * i;
        if (page_intersects(first, page_input[at], page_input[at + 1u].xyz)) {
            hit = 1u;
            break;
        }
    }
    page_hits[lane] = hit;
    workgroupBarrier();
    if (lane == 0u) {
        var dirty = 0u;
        for (var j = 0u; j < 64u; j++) {
            dirty |= page_hits[j];
        }
        // DrawIndirect(vertexCount, instanceCount, firstVertex, firstInstance)
        // then DispatchIndirect(x, y, z) padded to a full vec4.
        page_args[2u * group.x] = vec4<u32>(6u, dirty, 0u, 0u);
        page_args[2u * group.x + 1u] = vec4<u32>(dirty * u32(config.y), 1u, 1u, 0u);
    }
}
