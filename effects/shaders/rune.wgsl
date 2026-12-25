// A magic circle: two rings, spokes and marks that turn against each other.
// Params: spokes, turns per second. Zeros pick 8 and 0.1.
fn rune_line(d: f32, width: f32) -> f32 {
    return 1.0 - smoothstep(width * 0.5, width, abs(d));
}

fn surface(p: Particle) -> Surface {
    let spokes = select(8.0, p.params.x, p.params.x > 0.0);
    let rate = select(0.1, p.params.y, p.params.y != 0.0);
    let r = length(p.uv);
    let a = atan2(p.uv.y, p.uv.x) / 6.2831853;
    let outer = fract((a + p.seconds * rate) * spokes);
    let inner = fract((a - p.seconds * rate * 1.6) * spokes * 0.5);
    var ink = rune_line(r - 0.94, 0.03) + rune_line(r - 0.7, 0.02) + rune_line(r - 0.4, 0.02);
    ink = ink + rune_line(outer - 0.5, 0.06) * step(0.7, r) * step(r, 0.94);
    ink = ink + step(0.35, outer) * step(outer, 0.65) * rune_line(r - 0.82, 0.05);
    ink = ink + rune_line((inner - 0.5) * r, 0.02) * step(0.4, r) * step(r, 0.7);
    let haze = (1.0 - smoothstep(0.0, 1.0, r)) * 0.12;
    return painted(vec4<f32>(p.color.rgb, p.color.a * clamp(ink + haze, 0.0, 1.0)));
}
