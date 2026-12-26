// The copies of an HDR frame. The layers are put together in sRGB values, with 1
// for the UI luminance of the display. Without OUT this makes them from the
// frame, linear or PQ; with OUT it goes back.

#include "frame.wgsl"
#include "srgb.wgsl"
#include "pq.wgsl"

@group(1) @binding(1) var src: texture_2d<f32>;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return vec4<f32>(f32((i << 1u) & 2u) * 2.0 - 1.0, 1.0 - f32(i & 2u) * 2.0, 0.0, 1.0);
}

// Colours outside Rec.709 have values below 0. Mirror the curve for them.
@fragment
fn fs_main(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    let c = textureLoad(src, vec2<i32>(position.xy), 0).rgb;
#ifdef OUT
    let light = sign(c) * from_srgb(abs(c)) * frame.display.z;
    if (frame.display.w > 0.0) { return vec4<f32>(hdr10_pq(light), 1.0); }
    return vec4<f32>(light, 1.0);
#else
    var light = c;
    if (frame.display.w > 0.0) { light = from_hdr10_pq(c); }
    light /= frame.display.z;
    return vec4<f32>(sign(light) * srgb(abs(light)), 1.0);
#endif
}
