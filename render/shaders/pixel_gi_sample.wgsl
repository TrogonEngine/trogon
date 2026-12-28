// The traced reflection at a pixel. Per-pixel indirect light makes the
// texture taller than the view's other targets, so measure it here.
fn traced_reflection(p: vec2<f32>) -> vec4<f32> {
    let inside = clamp(p, vec2<f32>(0.5), frame.viewport.xy - vec2<f32>(0.5));
    return textureSampleLevel(rt_reflections, clamp_sampler, inside / vec2<f32>(textureDimensions(rt_reflections)), 0.0);
}

// E(n)/pi traced for the surface at p (pixel_gi.wgsl), and in w whether
// there is any. The first band under the reflections holds the light at
// the geometric normal, the second its gradient along the surface. That
// keeps the detail of normal maps the half-resolution trace never saw.
fn pixel_indirect(p: vec2<f32>, n: vec3<f32>) -> vec4<f32> {
    let band = i32(frame.target_size.y);
    let at = vec2<i32>(p);
    // A refraction snapshot has the same binding, but not these bands.
    if (i32(textureDimensions(rt_reflections).y) < 3 * band) { return vec4<f32>(0.0); }
    let light = textureLoad(rt_reflections, at + vec2<i32>(0, band), 0);
    if (light.w <= 0.0) { return vec4<f32>(0.0); }
    let slope = textureLoad(rt_reflections, at + vec2<i32>(0, 2 * band), 0).xyz;
    return vec4<f32>(light.rgb * clamp(1.0 + dot(slope, n), 0.2, 2.5), light.w);
}

// Each blended receiver reads the closest matching depth across the
// available bands. Uncovered cells and snapshots keep their ambient term.
fn pixel_blended(p: vec2<f32>, world: vec3<f32>) -> vec4<f32> {
    let band = i32(frame.target_size.y);
    let end = i32(textureDimensions(rt_reflections).y);
    let z = -(frame.view*vec4<f32>(world,1.0)).z;
    var distance = 0.01+0.025*z;
    var result = vec4<f32>(0.0);
    for(var i=3;i<7 && (i+1)*band<=end;i++){
        let v = textureLoad(rt_reflections,vec2<i32>(p)+vec2<i32>(0,i*band),0);
        if v.w>0.0 && abs(v.w-z)<distance {
            result=vec4<f32>(v.rgb,1.0);
            distance=abs(v.w-z);
        }
    }
    return result;
}

// How much of the sky's reflection a rough surface keeps: no more than the
// share of the sky's light that reaches it. Closed rooms otherwise shine.
fn traced_openness(light: vec3<f32>, sky: vec3<f32>) -> f32 {
    let luma = vec3<f32>(0.2126, 0.7152, 0.0722);
    return clamp(dot(light, luma) / max(dot(sky, luma), 0.00001), 0.0, 1.0);
}
