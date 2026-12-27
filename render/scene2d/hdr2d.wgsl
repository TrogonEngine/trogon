// The copies of an HDR frame, on which the scene is drawn in sRGB values as it
// is in SDR. Without OUT this makes them from the frame; with OUT it goes back.

#include "frame.wgsl"
#include "screen_light.wgsl"

@group(1) @binding(0) var src: texture_2d<f32>;
@group(2) @binding(0) var under: texture_2d<f32>; // the frame before the scene, or one white texel

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return vec4<f32>(f32((i << 1u) & 2u) * 2.0 - 1.0, 1.0 - f32(i & 2u) * 2.0, 0.0, 1.0);
}

@fragment
fn fs_main(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    let at = vec2<i32>(position.xy);
    let c = textureLoad(src, at, 0).rgb;
#ifdef OUT
    // Glow and added particles stop at white, as they do in SDR. Only what was
    // brighter before stays so.
    let most = textureLoad(under, min(at, vec2<i32>(textureDimensions(under)) - 1), 0).rgb;
    return vec4<f32>(output_from_screen(min(c, max(most, vec3<f32>(1.0)))), 1.0);
#else
    return vec4<f32>(screen_from_output(c), 1.0);
#endif
}
