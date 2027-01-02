// Graph-directed reads use the same descriptors, transforms and linear-light
// filtering as PBR. Explicit texels bypass normalized addressing and transforms.
fn graph_sample(slot: u32, coord: vec2<f32>) -> vec4<f32> {
    return atlas_sample(slot, coord, dpdx(coord), dpdy(coord));
}

fn graph_sample_grad(slot: u32, coord: vec2<f32>, dx: vec2<f32>, dy: vec2<f32>) -> vec4<f32> {
    return atlas_sample(slot, coord, dx, dy);
}

fn graph_sample_lod(slot: u32, coord: vec2<f32>, lod: f32) -> vec4<f32> {
    return atlas_sample_at(slot, coord, vec2<f32>(0.0), vec2<f32>(0.0), true, lod);
}

fn graph_dimensions(slot: u32, lod: f32) -> vec3<u32> {
    let wh = atlas_word(slot * 22u);
    let size = vec2<u32>(wh & 65535u, wh >> 16u);
    let level = u32(clamp(lod, 0.0, f32(firstLeadingBit(max(size.x, size.y)))));
    return vec3<u32>(max(vec2<u32>(1u), size >> vec2<u32>(level)), level);
}

fn graph_texture_size(slot: u32, lod: f32) -> vec2<f32> {
    return vec2<f32>(graph_dimensions(slot, lod).xy);
}

fn graph_texel_fetch(slot: u32, xy: vec2<f32>, lod: f32) -> vec4<f32> {
    let info = graph_dimensions(slot, lod);
    if !all(xy >= vec2<f32>(0.0)) || !all(xy < vec2<f32>(info.xy)) { return vec4<f32>(0.0); }
    let desc = slot * 22u;
    let offset = atlas_word(desc + 2u + info.z);
    return atlas_color(offset + u32(xy.y) * info.x + u32(xy.x), atlas_word(desc + 1u));
}
