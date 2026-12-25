// A tongue of fire, hottest at its root. Params: raggedness (0 to 1), noise
// scale. Zeros pick 0.8 and 1.6.
fn surface(p: Particle) -> Surface {
    let ragged = select(0.8, p.params.x, p.params.x > 0.0);
    let scale = select(1.6, p.params.y, p.params.y > 0.0);
    let n = fbm(vec2<f32>(p.uv.x * scale + p.seed * 53.0, p.uv.y * scale * 0.7 - p.seconds * 3.0));
    let rise = p.uv.y * 0.5 + 0.5;
    let width = mix(0.85, 0.15, rise) * smoothstep(0.0, 0.25, rise + 0.05);
    let x = abs(p.uv.x + (n - 0.5) * ragged * rise);
    let body = clamp((1.0 - x / max(width, 0.01)) * 1.5 + (n - 0.55) * ragged, 0.0, 1.0);
    let tip = 1.0 - smoothstep(0.55, 1.0, rise + (n - 0.5) * ragged * 0.6);
    let heat = body * tip;
    let hot = p.color.rgb * mix(vec3<f32>(1.0, 0.45, 0.2), vec3<f32>(1.0, 1.15, 1.6), heat * heat);
    return painted(vec4<f32>(hot, p.color.a * heat * (1.0 - smoothstep(0.85, 1.0, length(p.uv)))));
}
