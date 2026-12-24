// A circle with a sharp outer edge and a soft inner one. Params: width as a
// share of the radius. Zero picks 0.25.
fn surface(p: Particle) -> Surface {
    let width = max(select(0.25, p.params.x, p.params.x > 0.0), 0.06);
    let r = length(p.uv);
    let band = smoothstep(0.98 - width, 0.94, r) * (1.0 - smoothstep(0.94, 1.0, r));
    let wave = 0.75 + 0.25 * noise2(p.uv * 5.0 + vec2<f32>(p.seed * 31.0, p.seconds));
    return painted(vec4<f32>(p.color.rgb, p.color.a * band * wave));
}
