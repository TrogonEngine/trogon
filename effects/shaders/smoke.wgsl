// A torn puff of smoke that boils as it ages. Params: raggedness (0 to 1),
// noise scale. Zeros pick 0.7 and 1.8.
fn surface(p: Particle) -> Surface {
    let ragged = select(0.7, p.params.x, p.params.x > 0.0);
    let scale = select(1.8, p.params.y, p.params.y > 0.0);
    let at = p.uv * scale + vec2<f32>(p.seed * 61.0, p.seed * 37.0 - p.seconds * 0.35);
    let n = fbm(at);
    let edge = 1.0 - length(p.uv);
    let body = clamp(edge * 1.6 + (n - 0.5) * ragged * 1.8 - p.age * ragged * 0.35, 0.0, 1.0);
    // The noise is the height of the billows: its slope bends the ball.
    let dx = fbm(at + vec2<f32>(0.12, 0.0)) - n;
    let dy = fbm(at + vec2<f32>(0.0, 0.12)) - n;
    var s = painted(vec4<f32>(p.color.rgb, p.color.a * body * body * (3.0 - 2.0 * body) * clamp(edge * 5.0, 0.0, 1.0)));
    s.normal = normalize(ball(p.uv, 0.8) - vec3<f32>(dx, dy, 0.0) * 5.0 * ragged);
    return s;
}
