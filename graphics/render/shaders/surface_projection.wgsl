fn surface_hash(p: vec2<f32>) -> vec2<f32> {
    let q = fract(vec3<f32>(p.xyx) * vec3<f32>(0.1031,0.1030,0.0973));
    let h = q + dot(q, q.yzx + vec3<f32>(33.33));
    return fract((h.xx+h.yz)*h.zy);
}

fn surface_weights(normal: vec3<f32>) -> vec3<f32> {
    // The vertex cofactor transform preserves scale in the normal length.
    // Remove it before taking fourth powers, especially on small props.
    let n = normal * inverseSqrt(max(dot(normal, normal), 1e-30));
    let w = n*n*n*n;
    return w / max(0.00001, w.x+w.y+w.z);
}

fn surface_noise(p: vec2<f32>) -> f32 {
    let i = floor(p);
    let f = smoothstep(vec2<f32>(0.0),vec2<f32>(1.0),fract(p));
    return mix(mix(surface_hash(i).x,surface_hash(i+vec2<f32>(1,0)).x,f.x),
               mix(surface_hash(i+vec2<f32>(0,1)).x,surface_hash(i+vec2<f32>(1,1)).x,f.x),f.y);
}
