// Traced lighting, last stage (trogon.path_resolve): give the smoothed
// light its surfaces' colours at full resolution and add it to the picture.
// Glass replaces the picture, which only holds what lies behind.
#include "frame.wgsl"
#include "fullscreen.wgsl"
#include "surface_buffer.wgsl"
#include "path_resolve_pass.wgsl"
#include "path_data.wgsl"
#include "path_gloss.wgsl"
#ifdef GLASS
#include "fog.wgsl"
#endif

fn path_word(i: u32) -> u32 { return path_result[i]; }

@vertex
fn vs_main(@builtin(vertex_index) i: u32, @builtin(instance_index) band: u32) -> @builtin(position) vec4<f32> {
    if (band == 0u) { return fullscreen(i, 0.0); }
    let corner = vec2<f32>(f32((0x32u >> i) & 1u), f32((0x2cu >> i) & 1u));
    let row = mix(f32(band & 65535u), f32(band >> 16u), corner.y);
    return vec4<f32>(corner.x * 2.0 - 1.0, 1.0 - 2.0 * row / frame.viewport.y, 0.0, 1.0);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
    let pixel = vec2<i32>(pos.xy);
    let px = pixel - vec2<i32>(0, path_top());
    if (px.y < 0 || any(px >= path_size())) { return vec4<f32>(0.0); }
    let s = path_surface(path_at(path_surfaces(false), 3u, px));
    if (s.z <= 0.0) { return vec4<f32>(0.0); }
    let l = path_light(path_at(path_word(13u), 4u, px));
#ifdef GLASS
    if (s.kind != PATH_GLASS && s.kind != PATH_LAMP) { return vec4<f32>(0.0); }
    var through = max(l.specular, vec3<f32>(0.0));
    if path_flag(PATH_SPLIT_GLASS) { through=max(l.specular+l.diffuse,vec3<f32>(0.0)); }
    if (frame.fog.x > 0.0) {
        let ray = path_ray(vec2<f32>(px), false) * s.z;
        let dir = normalize(ray);
        through = mix(through, fog_light(dir), fog_cover(dir, length(ray)));
    }
    return vec4<f32>(through, 1.0);
#else
    if (s.kind != PATH_OPAQUE) { return vec4<f32>(0.0); }
    let t = surface_unpack(textureLoad(path_surface_map, pixel, 0));
    let f0 = mix(vec3<f32>(0.04), t.albedo, t.metal);
    let v = normalize(-path_ray(vec2<f32>(px), false));
    var n = t.normal;
    let facing = dot(n, v);
    if (facing < 0.02) { n = normalize(n + v * (0.02 - facing)); }
    let gloss = path_gloss(f0, max(t.rough, 0.045), max(dot(n, v), 0.0001));
    let c = l.diffuse * t.albedo * (1.0 - t.metal) + l.specular * gloss;
    return vec4<f32>(max(c, vec3<f32>(0.0)), 0.0);
#endif
}
