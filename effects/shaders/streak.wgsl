// A hot line along the particle, with its head at the top: for particles
// with a Stretch.
fn surface(p: Particle) -> Surface {
    let x = abs(p.uv.x);
    let rise = p.uv.y * 0.5 + 0.5;
    let taper = rise * (1.0 - smoothstep(0.9, 1.0, rise));
    let core = clamp(1.0 - x * 3.0, 0.0, 1.0);
    let halo = (1.0 - x) * (1.0 - x) * 0.35;
    return painted(vec4<f32>(p.color.rgb * (1.0 + core), p.color.a * taper * min(core + halo, 1.0)));
}
