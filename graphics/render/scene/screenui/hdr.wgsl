// The copies of an HDR frame. Without OUT this makes the sRGB values in which
// the layers are put together from the frame; with OUT it goes back.

#include "frame.wgsl"
#include "screen_light.wgsl"

@group(1) @binding(1) var src: texture_2d<f32>;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return vec4<f32>(f32((i << 1u) & 2u) * 2.0 - 1.0, 1.0 - f32(i & 2u) * 2.0, 0.0, 1.0);
}

@fragment
fn fs_main(@builtin(position) position: vec4<f32>) -> @location(0) vec4<f32> {
    let c = textureLoad(src, vec2<i32>(position.xy), 0).rgb;
#ifdef OUT
    return vec4<f32>(output_from_screen(c), 1.0);
#else
    return vec4<f32>(screen_from_output(c), 1.0);
#endif
}
