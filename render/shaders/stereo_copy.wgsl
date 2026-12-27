#include "fullscreen.wgsl"
#include "stereo_copy_pass.wgsl"

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

fn eye_coord(p: vec4<f32>) -> vec2<i32> {
    var xy = vec2<i32>(p.xy);
#ifdef RIGHT
    xy.x += i32(textureDimensions(stereo_depth).x / 2u);
#endif
    return xy;
}

@fragment
fn fs_depth(@builtin(position) p: vec4<f32>) -> @builtin(frag_depth) f32 {
    return textureLoad(stereo_depth, eye_coord(p), 0);
}

struct EyeSample {
    @builtin(frag_depth) depth: f32,
    @location(0) color: vec4<f32>,
};

@fragment
fn fs_color(@builtin(position) p: vec4<f32>) -> EyeSample {
    let xy = eye_coord(p);
    let color = textureLoad(stereo_color, xy, 0);
    if color.a == 0.0 { discard; }
    return EyeSample(textureLoad(stereo_depth, xy, 0), color);
}
