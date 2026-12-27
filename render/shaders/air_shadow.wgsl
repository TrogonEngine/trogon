// Integrate the shadow footprint of a shaft segment with a symmetric
// pair of filtered comparisons. Both positions stay inside the segment.
fn fog_cascade(p: vec3<f32>, delta: vec3<f32>, layer: u32, pair: bool) -> f32 {
    let clip = frame.cascades[layer] * vec4<f32>(p, 1.0);
    let uv = vec2<f32>(0.5 + 0.5 * clip.x, 0.5 - 0.5 * clip.y);
    if (any(uv < vec2<f32>(0.0)) || any(uv > vec2<f32>(1.0)) || clip.z < 0.0 || clip.z > 1.0) {
        return 1.0;
    }
    let z = clip.z + frame.shadow.y;
    if (!pair) {
        return textureSampleCompareLevel(fog_shadows, fog_compare, uv, i32(layer), z);
    }
    let offset = frame.cascades[layer] * vec4<f32>(delta, 0.0);
    let duv = vec2<f32>(0.5, -0.5)*offset.xy;
    let a = textureSampleCompareLevel(fog_shadows, fog_compare, uv-duv, i32(layer), z-offset.z);
    let b = textureSampleCompareLevel(fog_shadows, fog_compare, uv+duv, i32(layer), z+offset.z);
    return 0.5*(a+b);
}

fn fog_visibility(p: vec3<f32>, view_z: f32, delta: vec3<f32>, pair: bool) -> f32 {
    var layer = 0u;
    var near = 0.0;
    loop {
        if (layer >= frame.counts.y) { return 1.0; }
        if (view_z <= frame.cascade_splits[layer]) { break; }
        near = frame.cascade_splits[layer];
        layer = layer + 1u;
    }
    let shade = fog_cascade(p,delta,layer,pair);
    // Use the same overlap as surface shadows when crossing a split.
    let far = frame.cascade_splits[layer];
    let blend_start = far - (far-near)*frame.cluster_z.w;
    if (pair && layer+1u < frame.counts.y && view_z > blend_start) {
        let outer = fog_cascade(p,delta,layer+1u,pair);
        return mix(shade,outer,smoothstep(blend_start,far,view_z));
    }
    return shade;
}
