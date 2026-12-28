// The copies of an HDR frame, on which the scene is drawn in sRGB values as it
// is in SDR. This takes the sRGB values of the frame, with COPY puts them on the
// canvas of the scene, and with OUT goes back.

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
    let c = textureLoad(src, at, 0);
#ifdef OUT
    // The canvas has 8 bits and stops at white. Give back what that took from
    // the frame, as far as the scene lets it through.
    let frame_there = textureLoad(under, min(at, vec2<i32>(textureDimensions(under)) - 1), 0).rgb;
    let kept = floor(clamp(frame_there, vec3<f32>(0.0), vec3<f32>(1.0)) * 255.0 + 0.5) / 255.0;
    return vec4<f32>(output_from_screen(c.rgb + (frame_there - kept) * (1.0 - c.a)), 1.0);
#else
#ifdef COPY
    return vec4<f32>(c.rgb, 0.0);
#else
    return vec4<f32>(screen_from_output(c.rgb), 0.0);
#endif
#endif
}
