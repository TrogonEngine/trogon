// Opaque rigid casters need only their object positions and instance
// transforms. Use the same projection and atlas transform as shadow.wgsl.
#include "shadow_pass.wgsl"

@vertex
fn vs_main(@location(0) position: vec3<f32>,
           @location(4) m0: vec4<f32>, @location(5) m1: vec4<f32>,
           @location(6) m2: vec4<f32>, @location(7) m3: vec4<f32>) -> @builtin(position) vec4<f32> {
    let world = mat4x4<f32>(m0, m1, m2, m3) * vec4<f32>(position, 1.0);
    let clip = shadow.view_proj * world;
    if (shadow.tile.z > 0.0) {
        let side = shadow.tile.z / shadow.tile.w;
        let center = (shadow.tile.xy + vec2<f32>(0.5 * shadow.tile.z)) * (2.0 / shadow.tile.w) - vec2<f32>(1.0);
        return vec4<f32>(clip.xy * side + vec2<f32>(center.x, -center.y) * clip.w, clip.zw);
    }
    return clip;
}
