// Lightning from the bottom to the top of the particle, redrawn 20 times a
// second. Params: jaggedness, width. Zeros pick 0.5 and 0.07.
fn bolt_path(y: f32, key: f32, jag: f32) -> f32 {
    let ends = 1.0 - y * y; // both ends stay on the axis
    return ((noise2(vec2<f32>(y * 3.0 + key * 7.0, key)) - 0.5) * 1.4 +
        (noise2(vec2<f32>(y * 11.0, key + 40.0)) - 0.5) * 0.5) * jag * ends;
}

fn surface(p: Particle) -> Surface {
    let jag = select(0.5, p.params.x, p.params.x > 0.0);
    let width = select(0.07, p.params.y, p.params.y > 0.0);
    let key = floor(p.seconds * 20.0) + p.seed * 97.0;
    let d = abs(p.uv.x - bolt_path(p.uv.y, key, jag));
    let fork = abs(p.uv.x - bolt_path(p.uv.y, key, jag) - (p.uv.y - 0.1) * (hash21(vec2<f32>(key, 3.0)) - 0.5) * 1.5);
    let core = clamp(1.0 - d / width, 0.0, 1.0);
    let branch = clamp(1.0 - fork / (width * 0.6), 0.0, 1.0) * step(0.1, p.uv.y) * (1.0 - p.uv.y);
    let halo = pow(clamp(1.0 - d * 1.4, 0.0, 1.0), 4.0) * 0.35;
    let edge = 1.0 - smoothstep(0.8, 1.0, abs(p.uv.x));
    let light = p.color.rgb * (halo + branch) + (p.color.rgb + vec3<f32>(dot(p.color.rgb, vec3<f32>(0.33)))) * core;
    let a = clamp(core + branch + halo, 0.0, 1.0);
    return painted(vec4<f32>(light / max(a, 0.001), p.color.a * a * edge));
}
