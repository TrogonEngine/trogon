// Each tile holds a different sheet. Compare each depth before combining
// transmittance, including at a silhouette where only a fraction is covered.
fn glass_shadow(world: vec3<f32>, light: u32) -> vec3<f32> {
    let count = frame.glass_info[light];
    if count == 0u { return vec3<f32>(1.0); }
    let first = select(0u, frame.glass_info.x, light != 0u);
    let grid = frame.glass_info.w;
    let size = textureDimensions(shadow_map).x;
    let tile = f32(size / grid);
    var through = vec3<f32>(1.0);
    for (var i = first; i < first + count; i++) {
        let clip = (frame.glass_proj[i] * vec4<f32>(world, 1.0)).xyz;
        if any(abs(clip.xy) >= vec2<f32>(1.0)) || clip.z >= 1.0 { continue; }
        let local = (clip.xy * vec2<f32>(0.5, -0.5) + vec2<f32>(0.5)) * tile;
        let offset = vec2<f32>(f32(i % grid), f32(i / grid)) * tile;
        let uv = (offset + clamp(local, vec2<f32>(0.5), vec2<f32>(tile - 0.5))) / f32(size);
        // The sheet's own slope moves its lit side in front of it. A
        // receiver may be behind the fitted caster's far plane. Keep
        // clear texels (reverse depth zero) lit even in that case.
        let depth = max(1e-6, clip.z + 0.000005 + frame.glass_tint[i].w);
        let clear = textureSampleCompareLevel(shadow_map, shadow_sampler, uv, frame.glass_info.z, depth);
        through *= mix(frame.glass_tint[i].rgb, vec3<f32>(1.0), clear);
    }
    return through;
}
