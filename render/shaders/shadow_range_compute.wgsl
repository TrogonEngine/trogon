// One row per shadow projection. Every lane emits one indirect indexed
// command, in the same order as the mesh's original triangle ranges.
@group(0) @binding(0) var<storage, read> range_input: array<vec4<f32>>;
@group(0) @binding(1) var<storage, read_write> range_args: array<u32>;

@compute @workgroup_size(64)
fn cs_ranges(@builtin(global_invocation_id) id: vec3<u32>) {
    let count = u32(range_input[0].x);
    if (id.x >= count) { return; }
    let at = u32(range_input[0].y) + id.x * 2u;
    let c = range_input[at];
    let h = range_input[at+1u];
    let base = u32(range_input[0].z) + 5u * u32(c.w);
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
        let p = range_input[1u + id.y * 5u + j];
        let radius = dot(abs(p.xyz), half_size);
        let pad = 1e-5 * (abs(p.w) + dot(abs(p.xyz), abs(center)) + radius);
        if (dot(p.xyz, center) + p.w < -radius - pad) {
            visible = 0u;
            break;
        }
    }
    let dst = 5u * (id.y * count + id.x);
    range_args[dst] = u32(h.w);
    range_args[dst+1u] = visible;
    range_args[dst+2u] = (id.x - u32(info.x)) * u32(range_input[0].w);
    range_args[dst+3u] = 0u;
    range_args[dst+4u] = 0u;
}
