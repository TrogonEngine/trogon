// A drop of water: clear in the middle, bright at the rim, with a highlight.
fn surface(p: Particle) -> Surface {
    let r = length(p.uv);
    let n = ball(p.uv, 1.0);
    let rim = pow(1.0 - n.z, 2.0);
    let inside = 1.0 - smoothstep(0.88, 1.0, r);
    let spot = pow(max(dot(n, normalize(vec3<f32>(-0.4, 0.6, 0.7))), 0.0), 40.0);
    var s = painted(vec4<f32>(p.color.rgb, p.color.a * inside * (0.35 + 0.65 * rim + spot)));
    s.glow = p.color.rgb * spot * 0.8;
    s.normal = n;
    return s;
}
