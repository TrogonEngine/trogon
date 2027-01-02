// The two colour inputs of the shared filter layout are the reduced
// sprite layer and the full-size view-space scene distance.
#include "frame.wgsl"
#include "air_filter_pass.wgsl"
#include "fullscreen.wgsl"

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
#ifdef QUARTER
    let size = ceil(frame.viewport.xy / 4.0);
#else
    let size = ceil(frame.viewport.xy / 2.0);
#endif
    let pixel = pos.xy * size / frame.viewport.xy - 0.5;
    let base = vec2<i32>(floor(pixel));
    let frac = fract(pixel);
    let depth = textureLoad(prior_air, vec2<i32>(pos.xy), 0).r;
    var sum = vec4<f32>(0.0);
    var total = 0.0;
    for (var i = 0; i < 4; i++) {
        let offset = vec2<i32>(i % 2, i / 2);
        let q = clamp(base + offset, vec2<i32>(0), vec2<i32>(size) - vec2<i32>(1));
        let full = (vec2<f32>(q) + 0.5) * frame.viewport.xy / size;
        let other = textureLoad(prior_air, vec2<i32>(full), 0).r;
        // Never borrow smoke across a foreground silhouette.
        let delta = abs(other - depth) / max(0.02, 0.04 * min(depth, other));
        let bilinear = select(1.0 - frac, frac, offset == vec2<i32>(1));
        let w = bilinear.x * bilinear.y * max(0.0, 1.0 - delta);
        sum += textureLoad(raw_air, q, 0) * w;
        total += w;
    }
    return sum / max(total, 0.00001);
}
