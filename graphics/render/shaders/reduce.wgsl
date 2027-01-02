// One level of a texture made on the GPU (live_texture.go): four taps in
// each output pixel, so that a level of an odd size loses no texel.
#include "reduce_pass.wgsl"
#include "fullscreen.wgsl"

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
#ifdef DECAL_TILE
    let corners = array<vec2<f32>,6>(vec2<f32>(0,0),vec2<f32>(0,1),vec2<f32>(1,0),
        vec2<f32>(1,0),vec2<f32>(0,1),vec2<f32>(1,1));
    let uv = reduce.bounds.xy + corners[i] * reduce.bounds.zw;
    return vec4<f32>(uv * vec2<f32>(2,-2) + vec2<f32>(-1,1),0,1);
#else
    return fullscreen(i, 0.0);
#endif
}

fn reduce_tap(p: vec2<f32>) -> vec4<f32> {
    return textureSampleLevel(reduce_src, reduce_sampler, clamp(p, vec2<f32>(0.0), reduce.bounds.xy), reduce.bounds.z);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
#ifdef DECAL_TILE
    return textureSample(reduce_src,reduce_sampler,pos.xy*reduce.scale.xy-reduce.scale.zw);
#else
    let at = pos.xy * reduce.scale.xy;
    let q = reduce.scale.zw;
    return 0.25 * (reduce_tap(at - q) + reduce_tap(at + q) +
        reduce_tap(at + vec2<f32>(q.x, -q.y)) + reduce_tap(at + vec2<f32>(-q.x, q.y)));
#endif
}
