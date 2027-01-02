fn sort_outside(p: vec4<f32>, s: vec4<f32>) -> bool {
    return dot(p.xyz, s.xyz) + p.w < -s.w * length(p.xyz);
}

// Match Go's cmp.Compare on depth. Fold the signed zeros together and
// place NaNs before numeric values, preserving a total order even if
// an extreme transform overflows. Rejected entries sort after +Inf.
fn sort_depth(z: f32) -> u32 {
    let bits = bitcast<u32>(z);
    let magnitude = bits & 0x7fffffffu;
    if (magnitude == 0u) { return 0x80000000u; }
    if (magnitude > 0x7f800000u) { return 0u; }
    return select(bits ^ 0x80000000u, ~bits, bits >= 0x80000000u);
}
