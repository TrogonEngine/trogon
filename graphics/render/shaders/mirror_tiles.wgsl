// Clear requested tiles to reverse-Z far. Pad by 1/4 tile (UV 1/256,
// 1/128). At >= 1024x512 this covers ocean.wgsl's outer taps (.00075,
// .004), a bilinear texel and half-float rounding on both axes.
@vertex
fn vs_tiles(@builtin(vertex_index) i: u32, @builtin(instance_index) tile: u32,
            @location(0) needed:u32) -> @builtin(position) vec4<f32> {
    if (needed == 0u) { return vec4<f32>(0.0,0.0,0.0,1.0); }
    var corners = array<vec2<f32>,6>(
        vec2<f32>(-0.25,-0.25),vec2<f32>(1.25,-0.25),vec2<f32>(-0.25,1.25),
        vec2<f32>(-0.25,1.25),vec2<f32>(1.25,-0.25),vec2<f32>(1.25,1.25));
    let uv = (vec2<f32>(f32(tile%64u), f32(tile/64u)) + corners[i]) / vec2<f32>(64.0,32.0);
    return vec4<f32>(uv * vec2<f32>(2.0,-2.0) + vec2<f32>(-1.0,1.0),0.0,1.0);
}
