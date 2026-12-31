// Each tile holds a different sheet. Compare each depth before combining
// transmittance, including at a silhouette where only a fraction is covered.
fn glass_sheet(world: vec3<f32>, i: u32) -> vec3<f32> {
    let grid = frame.glass_info.w;
    let size = textureDimensions(shadow_map).x;
    let tile = f32(size / grid);
    let projected = frame.glass_proj[i] * vec4<f32>(world, 1.0);
    if projected.w <= 0.0 { return vec3<f32>(1.0); }
    let clip = projected.xyz / projected.w;
    if any(abs(clip.xy) >= vec2<f32>(1.0)) || clip.z >= 1.0 { return vec3<f32>(1.0); }
    let local = (clip.xy * vec2<f32>(0.5, -0.5) + vec2<f32>(0.5)) * tile;
    let offset = vec2<f32>(f32(i % grid), f32(i / grid)) * tile;
    let uv = (offset + clamp(local, vec2<f32>(0.5), vec2<f32>(tile - 0.5))) / f32(size);
    // The sheet's own slope moves its lit side in front of it. A
    // receiver may be behind the fitted caster's far plane. Keep
    // clear texels (reverse depth zero) lit even in that case.
    let depth = max(1e-6, clip.z + 0.000005 + frame.glass_tint[i].w);
    let clear = textureSampleCompareLevel(shadow_map, shadow_sampler, uv, frame.glass_info.z, depth);
    var transmission = frame.glass_tint[i].rgb;
    let u = frame.glass_uv[2u*i];
    if u.w > 0.0 && clear < 1.0 {
        let v = frame.glass_uv[2u*i+1u];
        let p = vec3<f32>(clip.xy,1.0);
        let st = fract(vec2<f32>(dot(p,u.xyz),dot(p,v.xyz)))*128.0-0.5;
        let base = vec2<i32>(floor(st));
        var image = vec4<f32>(0.0);
        for (var j=0u; j<4u; j++) {
            let delta = vec2<i32>(i32(j%2u),i32(j/2u));
            let weight = 1.0-abs(fract(st)-vec2<f32>(delta));
            let xy = vec2<u32>(base+delta+128) % 128u;
            let texel = unpack4x8unorm(ltc_table[u32(u.w)+xy.y*32u+xy.x/4u][xy.x%4u]);
            image += vec4<f32>(texel.rgb*texel.rgb,texel.a)*(weight.x*weight.y);
        }
        let uncovered = vec3<f32>(1.0-v.w);
        transmission = mix(vec3<f32>(1.0),uncovered+(transmission-uncovered)*image.rgb,image.a);
    }
    return mix(transmission, vec3<f32>(1.0), clear);
}

fn glass_shadow(world: vec3<f32>, light: u32) -> vec3<f32> {
    let first = select(0u, frame.glass_info.x, light != 0u);
    var through = vec3<f32>(1.0);
    for (var i = first; i < first + frame.glass_info[light]; i++) {
        through *= glass_sheet(world, i);
    }
    return through;
}

// The sheets in front of a local light, by its first shadow slot.
fn glass_lamp(world: vec3<f32>, slot: u32) -> vec3<f32> {
    var through = vec3<f32>(1.0);
    for (var i = frame.glass_info.x + frame.glass_info.y; i < 16u; i++) {
        let owner = frame.glass_lamps[i / 4u][i % 4u];
        if owner == 0u { break; }
        if owner == slot + 1u { through *= glass_sheet(world, i); }
    }
    return through;
}
