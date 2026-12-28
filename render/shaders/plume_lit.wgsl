struct PlumeLight { sun: f32, sky: f32, glow: vec3<f32> };

fn plume_coarse(i: u32, c: vec3<f32>) -> PlumeLight {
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

// Only half-grid nodes carry a correction. A missing node has a zero
// correction, so neighbouring cells agree on every shared face.
fn plume_lit(i: u32, c: vec3<f32>) -> PlumeLight {
    var out = plume_coarse(i, c);
    if (plumes.scatter.y == 0u) { return out; }
    let n = plumes.count.z;
    let p = clamp(c / plumes.items[i].lattice.xyz, vec3<f32>(0.0), vec3<f32>(1.0)) * f32(2u * (n - 1u));
    let base = min(vec3<u32>(p), vec3<u32>(2u*n - 3u));
    let f = p - vec3<f32>(base);
    for (var k = 0u; k < 8u; k++) {
        let corner = vec3<u32>(k & 1u, (k >> 1u) & 1u, k >> 2u);
        let node = base + corner;
        let v = node / 2u;
        let part = (node.x & 1u) + 2u*(node.y & 1u) + 4u*(node.z & 1u);
        if (part == 0u) { continue; }
        let at = plume_light[plumes.scatter.y + i*plumes.scatter.w + v.x + n*(v.y + n*v.z)];
        if (at == 0u) { continue; }
        let src = at + 2u*(part - 1u);
        let w3 = select(1.0 - f, f, corner == vec3<u32>(1u));
        let weight = w3.x * w3.y * w3.z;
        let bits = plume_light[src];
        out.sun += weight * (f32(bits & 16383u) / 8191.0 - 1.0);
        out.sky += weight * (f32((bits >> 14u) & 16383u) / 8191.0 - 1.0);
        let sign = select(vec3<f32>(1.0), vec3<f32>(-1.0), (vec3<u32>(bits >> 28u) & vec3<u32>(1u,2u,4u)) != vec3<u32>(0u));
        out.glow += weight * sign * plume_unpack(plume_light[src + 1u]);
    }
    out.sun = clamp(out.sun, 0.0, 1.0);
    out.sky = clamp(out.sky, 0.0, 1.0);
    out.glow = max(out.glow, vec3<f32>(0.0));
    return out;
}

fn plume_phase(g: f32, c: f32) -> f32 {
    return (1.0 - g * g) / pow(max(0.01, 1.0 + g * g - 2.0 * g * c), 1.5);
}
