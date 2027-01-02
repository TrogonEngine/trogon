// The light that auto exposure measures (god3.exposure_tiles): 16 by 16
// texels, the mean logarithm of the luminance in each part of the picture,
// over 4 by 4 taps. The air and the water before the scene count too: they
// can be far brighter than what lies behind them.
#include "frame.wgsl"
#include "post_pass.wgsl"
#include "fullscreen.wgsl"
#include "weather_fog.wgsl"
#include "weather_lens.wgsl"
#include "smoke.wgsl"
#include "water_view.wgsl"

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

const TILES: f32 = 16.0;

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
    var sum = 0.0;
    for (var i = 0; i < 16; i = i + 1) {
        let uv = (floor(pos.xy) + (vec2<f32>(f32(i % 4), f32(i / 4)) + 0.5) / 4.0) / TILES;
        var c = textureSampleLevel(hdr, post_sampler, target_uv(uv * frame.viewport.xy), 0.0).rgb;
        // The same place in each step of every ray keeps the measure steady.
        let air = atmosphere(uv, lens_depth(uv), 0.5);
        c = c * air.w + air.rgb;
        if (frame.smoke_box.w > 0.0) {
            let plume = smoke_ray(uv);
            c = c * plume.w + plume.rgb;
        }
        c = through_water(uv, c);
        sum = sum + log2(clamp(dot(c, scene_luma()), 1e-5, 1e5));
    }
    return vec4<f32>(sum / 16.0, 0.0, 0.0, 1.0);
}
