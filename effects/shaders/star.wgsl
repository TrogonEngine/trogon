// A sparkle that twinkles. Params: points, sharpness. Zeros pick 4 and 6.
fn surface(p: Particle) -> Surface {
    let points = select(4.0, p.params.x, p.params.x > 0.0);
    let sharp = select(6.0, p.params.y, p.params.y > 0.0);
    let r = length(p.uv);
    let ray = pow(abs(cos(atan2(p.uv.x, p.uv.y) * points * 0.5)), sharp);
    let reach = mix(0.22, 1.0, ray);
    let body = clamp(1.0 - r / reach, 0.0, 1.0);
    let core = clamp(1.0 - r * 4.0, 0.0, 1.0);
    let twinkle = 0.7 + 0.3 * sin(p.seconds * 14.0 + p.seed * 40.0);
    return painted(vec4<f32>(p.color.rgb * (1.0 + core * 2.0), p.color.a * min(body * body * 1.6 + core, 1.0) * twinkle));
}
