// Two adjacent viewports, one draw. Only non-fading batches are packed
// into this stream. Their spare fade attribute selects the eye.
#include "frame.wgsl"
#include "mesh.wgsl"

struct StereoOut {
    @builtin(position) @invariant clip: vec4<f32>,
    @location(0) uv: vec2<f32>,
    @location(1) color: vec4<f32>,
    @location(2) @interpolate(flat) eye: f32,
};

@vertex
fn vs_main(in: VSIn) -> StereoOut {
    let world = world_position(in);
    var p = screen_position(in, frame.view_proj, world);
    if in.fade > 0.5 {
        p = screen_position(in, frame.stereo_proj, world);
    }
    p.x = 0.5 * (p.x + (in.fade * 2.0 - 1.0) * p.w);
    return StereoOut(p, in.uv, in.color, in.fade);
}

@fragment
fn fs_main(in: StereoOut) -> @location(0) vec4<f32> {
    let texel = textureSample(base_color_tex, material_sampler, in.uv);
    // Clipping against the atlas alone would admit geometry from the
    // neighbouring frustum. Sample before discard for valid gradients.
    if (in.clip.x >= frame.viewport.x) != (in.eye > 0.5) { discard; }
    return vec4<f32>((material.base_color * in.color * texel).rgb, 1.0);
}
