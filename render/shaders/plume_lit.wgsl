struct PlumeLight { sun: f32, sky: f32, glow: vec3<f32> };

fn plume_unpack(v: u32) -> vec3<f32> {
    return vec3<f32>(vec3<u32>(v & 511u, (v >> 9u) & 511u, (v >> 18u) & 511u)) * exp2(f32(v >> 27u) - 24.0);
}

fn plume_lit(i: u32, c: vec3<f32>) -> PlumeLight {
    let n = plumes.count.z;
    let p = clamp(c / plumes.items[i].lattice.xyz, vec3<f32>(0.0), vec3<f32>(1.0)) * f32(n - 1u);
    let base = min(vec3<u32>(p), vec3<u32>(n - 2u));
    let f = p - vec3<f32>(base);
    var out: PlumeLight;
    for (var k = 0u; k < 8u; k++) {
        let corner = vec3<u32>(k & 1u, (k >> 1u) & 1u, k >> 2u);
        let w3 = select(1.0 - f, f, corner == vec3<u32>(1u));
        let w = w3.x * w3.y * w3.z;
        let v = base + corner;
        let at = plumes.items[i].place.z + 2u * (v.x + n * (v.y + n * v.z));
        let shade = plume_light[at];
        out.sun += w * f32(shade & 0xffffu) / 65535.0;
        out.sky += w * f32(shade >> 16u) / 65535.0;
        out.glow += w * plume_unpack(plume_light[at + 1u]);
    }
    return out;
}

fn plume_phase(g: f32, c: f32) -> f32 {
    return (1.0 - g * g) / pow(max(0.01, 1.0 + g * g - 2.0 * g * c), 1.5);
}
