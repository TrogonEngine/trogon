#include "types.wgsl"

@group(0) @binding(0) var<uniform> frame: Frame;
// How trodden plants lean, now and in the last frame (grass.wgsl). Only the
// vertex stage may read it: the fragment stage has no picture left.
@group(0) @binding(1) var bend_field: texture_2d<f32>;

// A parallel camera has one ray origin per pixel, on the camera plane.
// Perspective rays share the eye.
fn view_origin(world: vec3<f32>) -> vec3<f32> {
    if frame.proj[3].w == 0.0 { return frame.camera_pos.xyz; }
    let back = vec3<f32>(frame.view[0].z, frame.view[1].z, frame.view[2].z);
    return world - back * dot(back, world - frame.camera_pos.xyz);
}

fn scene_luma()->vec3<f32>{
    return select(vec3<f32>(0.2126,0.7152,0.0722),vec3<f32>(0.2627,0.6780,0.0593),frame.working_space==1u);
}

// Game presets trade raw packet samples for smoother shading in motion.
// Probe captures and views without a preset retain the reference kernels.
fn game_filters() -> bool {
    return frame.cluster_z.z > 0.5;
}

// The current jittered raster location corresponding to an unjittered
// output pixel. History, motion and depth must agree on the same source.
fn reconstruction_uv(uv: vec2<f32>) -> vec2<f32> {
    if (frame.temporal_upscale == 0u) { return uv; }
    return clamp(uv + frame.temporal_jitter.xy*vec2<f32>(0.5,-0.5),
                 vec2<f32>(0.0),vec2<f32>(1.0)-0.5*frame.viewport.zw);
}

// target_uv returns the texture coordinates of the point p, in the view's
// pixels, in a render target of the view, which is allocated for its size
// bucket and drawn in its top-left frame.viewport.xy pixels. p is kept
// half a texel inside that part, so bilinear taps never reach the unused
// border; inside it this is what clamp-to-edge sampling of a target of
// the view's exact size gives.
fn target_uv(p: vec2<f32>) -> vec2<f32> {
    return clamp(p, vec2<f32>(0.5), frame.viewport.xy - vec2<f32>(0.5)) * frame.target_size.zw;
}

// Both arguments are masks of excluded channels. Light flags in the
// upper bits do not participate.
fn direct_gain(excluded: u32, light: u32) -> f32 {
    return select(1.0, 0.0, ((excluded | light) & 255u) == 255u);
}
