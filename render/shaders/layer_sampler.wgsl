// scene3d/atlas.go stores unscaled image levels in a single RGBA8 binding.
// Every slot has 22 little-endian words with dimensions, filter modes,
// 14 mip offsets and an optional affine transform in the final six words.
fn atlas_load(index: u32) -> vec4<f32> {
    let stride = textureDimensions(occlusion_tex, 0).x;
    return textureLoad(occlusion_tex, vec2<i32>(i32(index % stride), i32(index / stride)), 0);
}

fn atlas_word(index: u32) -> u32 {
    let b = vec4<u32>(atlas_load(index) * 255.0 + vec4<f32>(0.5));
    return b.x | (b.y << 8u) | (b.z << 16u) | (b.w << 24u);
}

fn atlas_uv(x: f32, mode: u32) -> f32 {
    if mode == 1u { return clamp(x, 0.0, 1.0); }
    if mode == 2u { return 1.0 - abs(2.0 * fract(0.5 * x) - 1.0); }
    return fract(x);
}

fn atlas_color(index: u32, flags: u32) -> vec4<f32> {
    let c = atlas_load(index);
    if (flags & 256u) == 0u { return c; }
    // Decode before filtering, leaving the alpha channel linear.
    let rgb = select(pow((c.rgb + vec3<f32>(0.055)) / 1.055, vec3<f32>(2.4)), c.rgb / 12.92,
                     c.rgb <= vec3<f32>(0.04045));
    return vec4<f32>(rgb, c.a);
}

fn atlas_level(desc: u32, size: vec2<u32>, level: u32, flags: u32, uv: vec2<f32>, nearest: bool) -> vec4<f32> {
    let at = atlas_word(desc + 2u + level);
    let dim = max(vec2<u32>(1u), size >> vec2<u32>(level));
    let xy = uv * vec2<f32>(dim);
    if nearest {
        let p = min(vec2<u32>(xy), dim - vec2<u32>(1u));
        return atlas_color(at + p.x + p.y * dim.x, flags);
    }
    let p = xy - vec2<f32>(0.5);
    let w = fract(p);
    let first = floor(p);
    let last = dim - vec2<u32>(1u);
    let repeat_axis = vec2<bool>((flags & 3u) == 0u, (flags & 12u) == 0u);
    let lo = select(vec2<u32>(max(first, vec2<f32>(0.0))), last, repeat_axis & (first < vec2<f32>(0.0)));
    let next = vec2<u32>(first + vec2<f32>(1.0));
    let hi = select(min(next, last), vec2<u32>(0u), repeat_axis & (next >= dim));
    let top = at + lo.y * dim.x;
    let bottom = at + hi.y * dim.x;
    return mix(mix(atlas_color(top + lo.x, flags), atlas_color(top + hi.x, flags), w.x),
               mix(atlas_color(bottom + lo.x, flags), atlas_color(bottom + hi.x, flags), w.x), w.y);
}

fn atlas_sample_at(slot: u32, coord: vec2<f32>, dx: vec2<f32>, dy: vec2<f32>, fixed: bool, requested: f32) -> vec4<f32> {
    let desc = slot * 22u;
    let wh = atlas_word(desc);
    let size = vec2<u32>(wh & 65535u, wh >> 16u);
    let flags = atlas_word(desc + 1u);
    var st = coord;
    var gx = dx;
    var gy = dy;
    if (flags & 512u) != 0u {
        let u = bitcast<vec3<f32>>(vec3<u32>(atlas_word(desc+16u), atlas_word(desc+17u), atlas_word(desc+18u)));
        let v = bitcast<vec3<f32>>(vec3<u32>(atlas_word(desc+19u), atlas_word(desc+20u), atlas_word(desc+21u)));
        st = vec2<f32>(dot(u.xy, coord)+u.z, dot(v.xy, coord)+v.z);
        gx = vec2<f32>(dot(u.xy, dx), dot(v.xy, dx));
        gy = vec2<f32>(dot(u.xy, dy), dot(v.xy, dy));
    }
    let uv = vec2<f32>(atlas_uv(st.x, flags & 3u), atlas_uv(st.y, (flags >> 2u) & 3u));
    let span_x = gx * vec2<f32>(size);
    let span_y = gy * vec2<f32>(size);
    let rho = max(dot(span_x, span_x), dot(span_y, span_y));
    let nearest = (flags & select(16u, 32u, select(rho > 1.0, requested > 0.0, fixed))) != 0u;
    let last = firstLeadingBit(max(size.x, size.y));
    let inferred = select(0.5 * log2(max(1.0, rho)), 0.0, (flags & 128u) != 0u);
    let lod = clamp(select(inferred, requested, fixed), 0.0, f32(last));
    let level = u32(lod + select(0.0, 0.5, (flags & 64u) != 0u));
    let low = atlas_level(desc, size, level, flags, uv, nearest);
    if level == last || (flags & 64u) != 0u || fract(lod) == 0.0 { return low; }
    return mix(low, atlas_level(desc, size, level + 1u, flags, uv, nearest), fract(lod));
}

fn atlas_sample(slot: u32, coord: vec2<f32>, dx: vec2<f32>, dy: vec2<f32>) -> vec4<f32> {
    return atlas_sample_at(slot, coord, dx, dy, false, 0.0);
}
