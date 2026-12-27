// Tiles of a tile map (trogon.scene2d.tiles): one instance per tile, a
// clip-space rectangle (left, top, right, bottom), the tile's part of the
// tileset in texture coordinates (left, top, right, bottom), and its light,
// height in pixels, shine and 1 with a normal map. The tileset is sampled at
// its first level with the nearest texel, so tiles that touch do not bleed
// into each other. A texel is linear light, as an sRGB texture gives it.
// Feature keys: LINEAR_OUT for outputs that encode sRGB themselves, and GLOW,
// where tiles only cover what glows. light2d.wgsl comes before this file.

@group(1) @binding(0) var tile_texture: texture_2d<f32>;
@group(1) @binding(1) var tile_sampler: sampler;
@group(2) @binding(0) var tile_normals: texture_2d<f32>;
@group(2) @binding(1) var normal_sampler: sampler;

struct TileOut {
    @builtin(position) clip: vec4<f32>,
    @location(0) uv: vec2<f32>,
    @location(1) @interpolate(flat) relief: vec4<f32>,
};

@vertex
fn vs_main(@builtin(vertex_index) i: u32, @location(0) rect: vec4<f32>,
           @location(1) part: vec4<f32>, @location(2) relief: vec4<f32>) -> TileOut {
    var p = rect.xy;
    var uv = part.xy;
    if (i == 1u || i == 4u || i == 5u) { p.x = rect.z; uv.x = part.z; }
    if (i == 2u || i == 3u || i == 5u) { p.y = rect.w; uv.y = part.w; }
    var out: TileOut;
    out.clip = vec4<f32>(p, 0.0, 1.0);
    out.uv = uv;
    out.relief = relief;
    return out;
}

@fragment
fn fs_main(in: TileOut) -> @location(0) vec4<f32> {
    let c = textureSampleLevel(tile_texture, tile_sampler, in.uv, 0.0);
    let map = textureSampleLevel(tile_normals, normal_sampler, in.uv, 0.0);
#ifdef GLOW
    return vec4<f32>(0.0, 0.0, 0.0, c.a);
#else
    var rgb = c.rgb;
    if (in.relief.x > 0.0) {
        let n = select(vec3<f32>(0.0, 0.0, 1.0), normalize(map.xyz * 2.0 - 1.0), in.relief.w > 0.5);
        let light = l2_lit(vec3<f32>(in.clip.xy, in.relief.y), n, 0.0, in.relief.z);
        rgb = rgb * mix(vec3<f32>(1.0), light.rgb, in.relief.x) + vec3<f32>(light.w);
    }
    if (any(lighting.grade.xyz != vec3<f32>(0.0))) { rgb = l2_grade(rgb); }
    if (in.relief.x > 0.0) { return vec4<f32>(l2_shown(rgb), c.a); }
#ifdef LINEAR_OUT
    return vec4<f32>(rgb, c.a);
#else
    let hi = 1.055 * pow(max(rgb, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.4)) - 0.055;
    return vec4<f32>(select(hi, rgb * 12.92, rgb <= vec3<f32>(0.0031308)), c.a);
#endif
#endif
}
