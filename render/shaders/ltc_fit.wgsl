// ltc_cell unpacks a cell's inverse matrix terms m00, m02, m20, m22.
fn ltc_cell(c: vec4<u32>) -> vec4<f32> {
    return vec4<f32>(unpack2x16float(c.x), unpack2x16float(c.y));
}

// LtcFit is the table's lobe for a roughness and a view angle: what turns
// it into a cosine, and its scale and Fresnel terms.
struct LtcFit {
    minv: mat3x3<f32>,
    lobe: vec2<f32>,
};

fn ltc_fit(rough: f32, nv: f32) -> LtcFit {
    // The table's cells, bilinearly: 64 roughnesses by 64 view angles.
    let cell = clamp(vec2<f32>(rough, sqrt(1.0 - clamp(nv, 0.0, 1.0))), vec2<f32>(0.0), vec2<f32>(1.0)) * 63.0;
    let c0 = vec2<u32>(floor(cell));
    let c1 = min(c0 + vec2<u32>(1u), vec2<u32>(63u));
    let part = cell - floor(cell);
    let a = ltc_table[c0.x + c0.y * 64u];
    let b = ltc_table[c1.x + c0.y * 64u];
    let c = ltc_table[c0.x + c1.y * 64u];
    let d = ltc_table[c1.x + c1.y * 64u];
    let m = mix(mix(ltc_cell(a), ltc_cell(b), part.x), mix(ltc_cell(c), ltc_cell(d), part.x), part.y);
    let lobe = mix(mix(unpack2x16float(a.z), unpack2x16float(b.z), part.x), mix(unpack2x16float(c.z), unpack2x16float(d.z), part.x), part.y);
    let minv = mat3x3<f32>(vec3<f32>(m.x, 0.0, m.y), vec3<f32>(0.0, 1.0, 0.0), vec3<f32>(m.z, 0.0, m.w));
    return LtcFit(minv, lobe);
}
