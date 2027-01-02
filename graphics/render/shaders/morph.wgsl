// A high address bit signals float attributes. In geometric targets two snorm16 components
// share a word. The low two address bits encode the target format:
// 0 dense positions, 1 sparse positions, 2 with normals, 3 with tangents.
struct MorphActive {
    scale: vec3<f32>, // weight times the largest position, normal and tangent delta
    address: u32,     // tagged word offset into morph_deltas
};
@group(3) @binding(1) var<storage, read> morph_deltas: array<u32>;
@group(3) @binding(2) var<storage, read> morph_active: array<MorphActive>;

#include "baked.wgsl"

// UV1 and tint are deltas for the optional extra vertex input. The
// instance color and picking ID are independent of vertex color.
struct MorphResult {
    vertex: VSIn,
    uv1: vec2<f32>,
    tint: vec4<f32>,
};

fn delta2(at: u32) -> vec2<f32> {
    return vec2<f32>(baked_float(at), baked_float(at + 1u));
}

fn delta3(at: u32) -> vec3<f32> {
    return vec3<f32>(delta2(at), baked_float(at + 2u));
}

fn morph_vertex(raw: VSIn) -> MorphResult {
    var result: MorphResult;
    // A count no instance can have marks a baked motion.
    if ((raw.morphs & 31u) == 31u) {
        result.vertex = baked(raw);
        return result;
    }
    var uv = raw.uv;
    var pos = raw.pos;
    var normal = raw.normal;
    var tangent = raw.tangent.xyz;
    let first = raw.morphs >> 5u;
    let bit = 1u << (raw.vertex & 31u);
    for (var i = first; i < first + (raw.morphs & 31u); i++) {
        let m = morph_active[i];
        // Attribute records store only the channels in the mask, in
        // float32 format. One lookup covers geometry, both UVs and RGBA.
        if ((m.address & 0x80000000u) != 0u) {
            let header = m.address & 0x7fffffffu;
            let flags = morph_deltas[header];
            let width = morph_deltas[header + 1u];
            var cursor = header + 2u + raw.vertex * width;
            if ((flags & 64u) != 0u) {
                let block = header + 2u + (raw.vertex >> 5u) * 2u;
                let mask = morph_deltas[block];
                if ((mask & bit) == 0u) { continue; }
                cursor = morph_deltas[block + 1u] + countOneBits(mask & (bit - 1u)) * width;
            }
            let w = m.scale.x;
            if ((flags & 1u) != 0u) { pos += delta3(cursor) * w; cursor += 3u; }
            if ((flags & 2u) != 0u) { normal += delta3(cursor) * w; cursor += 3u; }
            if ((flags & 4u) != 0u) { tangent += delta3(cursor) * w; cursor += 3u; }
            if ((flags & 8u) != 0u) { uv += delta2(cursor) * w; cursor += 2u; }
            if ((flags & 16u) != 0u) { result.uv1 += delta2(cursor) * w; cursor += 2u; }
            if ((flags & 32u) != 0u) {
                result.tint += vec4<f32>(delta2(cursor), delta2(cursor + 2u)) * w;
            }
            continue;
        }
        let kind = m.address & 3u;
        let base = m.address & 0xfffffffcu;
        var at = base + raw.vertex * 2u;
        if (kind != 0u) {
            let block = base + (raw.vertex >> 5u) * 2u;
            let mask = morph_deltas[block];
            if ((mask & bit) == 0u) {
                continue;
            }
            let stride = select(kind + 1u, 5u, kind == 3u);
            at = morph_deltas[block + 1u] + countOneBits(mask & (bit - 1u)) * stride;
        }
        let a = unpack2x16snorm(morph_deltas[at]);
        let b = unpack2x16snorm(morph_deltas[at + 1u]);
        pos += vec3<f32>(a, b.x) * m.scale.x;
        if (kind >= 2u) {
            let c = unpack2x16snorm(morph_deltas[at + 2u]);
            normal += vec3<f32>(b.y, c) * m.scale.y;
        }
        if (kind == 3u) {
            let d = unpack2x16snorm(morph_deltas[at + 3u]);
            let e = unpack2x16snorm(morph_deltas[at + 4u]);
            tangent += vec3<f32>(d, e.x) * m.scale.z;
        }
    }
    var out = raw;
    out.pos = pos;
    out.uv = uv;
    let square = dot(normal, normal);
    if (square > 1e-12) {
        out.normal = normal * inverseSqrt(square);
    }
#ifdef SKINNED
    // Paired line normals hold a point, including its displacement.
    if (raw.joints_in.x >= 16384.0) { out.normal = normal; }
#endif
    out.tangent = vec4<f32>(tangent, raw.tangent.w);
    result.vertex = out;
    return result;
}

fn morph(raw: VSIn) -> VSIn {
    return morph_vertex(raw).vertex;
}
