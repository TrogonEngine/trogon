// The scissor ends at the bottom right of the panel. Leave the pixels
// above and to its left clear, and read only the active part of the bucket.
#include "blit_pass.wgsl"
#include "fullscreen.wgsl"
#ifdef COLOR_VISION
#include "srgb.wgsl"
#include "pq.wgsl"

// The filter works on linear light. It maps greys to themselves.
fn color_vision(c: vec3<f32>) -> vec3<f32> {
#ifdef SRGB_OUT
    let rgb = from_srgb(c);
#else
#ifdef HDR10_OUT
    let rgb = from_hdr10_pq(c);
#else
    let rgb = c;
#endif
#endif
    let seen = vec3<f32>(dot(blit_rect.vision[0].xyz, rgb), dot(blit_rect.vision[1].xyz, rgb), dot(blit_rect.vision[2].xyz, rgb));
#ifdef SRGB_OUT
    return srgb(clamp(seen, vec3<f32>(0.0), vec3<f32>(1.0)));
#else
#ifdef HDR10_OUT
    return hdr10_pq(seen);
#else
    return seen;
#endif
#endif
}
#endif

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
    let p = pos.xy - blit_rect.origin.xy;
    if (p.x < 0.0 || p.y < 0.0) {
        discard;
    }
    let c = textureLoad(blit_src, vec2<i32>(p), 0);
#ifdef COLOR_VISION
    return vec4<f32>(color_vision(c.rgb), c.a);
#else
    return c;
#endif
}
