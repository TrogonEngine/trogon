// A solid chunk with flat facets. Params: sides, roughness of the outline (0
// to 1). Zeros pick 5 and 0.35.
fn surface(p: Particle) -> Surface {
    let sides = select(5.0, p.params.x, p.params.x > 0.0);
    let rough = select(0.35, p.params.y, p.params.y > 0.0);
    let turn = atan2(p.uv.y, p.uv.x) / 6.2831853 + 0.5;
    let face = floor(turn * sides);
    let key = p.seed * 91.0;
    let mid = (face + 0.5) / sides * 6.2831853 - 3.1415927;
    let out = vec2<f32>(cos(mid), sin(mid));
    let reach = 0.75 * (1.0 - rough * hash21(vec2<f32>(face, key)));
    let inside = 1.0 - smoothstep(reach - 0.04, reach, dot(p.uv, out));
    var s = painted(vec4<f32>(p.color.rgb * (0.8 + 0.4 * hash21(vec2<f32>(key, face + 9.0))), p.color.a * inside));
    s.normal = normalize(vec3<f32>(out * (0.35 + 0.5 * hash21(vec2<f32>(face + 5.0, key))), 0.6));
    return s;
}
