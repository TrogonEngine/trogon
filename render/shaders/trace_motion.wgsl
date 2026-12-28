// XY motion is expressed in stable NDC. Path history stays on this frame's
// raster grid. Pixel GI follows the previous frame's jitter instead.
// A negative validity tag means a newly visible point, zero a static point.
fn traced_previous(camera:vec3<f32>, px:vec2<i32>, velocity:vec4<f32>, size:vec2<f32>, jitter:vec2<f32>) -> vec3<f32> {
    if velocity.w == 0.0 { return camera; }
    if velocity.w < 0.0 || velocity.z <= 0.0 { return vec3<f32>(0.0); }
    let uv = (vec2<f32>(px)+0.5)*frame.viewport.zw + (velocity.xy+jitter)*vec2<f32>(0.5,-0.5);
    if any(uv<vec2<f32>(0.0)) || any(uv>=vec2<f32>(1.0)) { return vec3<f32>(0.0); }
    if frame.proj[3].w!=0.0 {
        return vec3<f32>(uv*size,(frame.proj[3].z-velocity.z)/frame.proj[2].z);
    }
    // Infinite reverse-Z has constant clip z (the previous near plane).
    return vec3<f32>(uv*size,frame.motion_previous[3].z/velocity.z);
}
