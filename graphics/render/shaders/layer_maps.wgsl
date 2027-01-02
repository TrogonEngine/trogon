// One shader variant covers all combinations of independent glTF maps.
struct LayerSamples {
    base: vec4<f32>,
    mr: vec4<f32>,
    normal: vec4<f32>,
    glow: vec4<f32>,
    ao: vec4<f32>,
    coat: vec2<f32>,
    coat_normal: vec3<f32>,
    glass: vec2<f32>,
    film: vec2<f32>,
    sheen: vec4<f32>,
    anisotropy: vec3<f32>,
    specular: vec4<f32>,
};

fn layer_samples(uv: vec2<f32>, uv1: vec2<f32>) -> LayerSamples {
    var samples: LayerSamples;
    samples.ao = vec4<f32>(1.0);
    samples.coat = vec2<f32>(1.0);
    samples.glass = vec2<f32>(1.0);
    samples.film = vec2<f32>(1.0);
    samples.sheen = vec4<f32>(1.0);
    samples.anisotropy = vec3<f32>(1.0, 0.0, 1.0);
    samples.specular = vec4<f32>(1.0);
    let dx = dpdx(uv);
    let dy = dpdy(uv);
    let dx1 = dpdx(uv1);
    let dy1 = dpdy(uv1);
    for (var bits = material.neural.x; bits != 0u; bits &= bits - 1u) {
        let slot = firstTrailingBit(bits);
        let other = (material.neural.y & (1u << slot)) != 0u;
        let c = atlas_sample(slot, select(uv, uv1, other), select(dx, dx1, other), select(dy, dy1, other));
        switch slot {
        case 0u: { samples.base = c; }
        case 1u: { samples.mr = c; }
        case 2u: { samples.normal = c; }
        case 3u: { samples.glow = c; }
        case 4u: { samples.ao = c; }
        case 5u: { samples.coat.x = c.r; }
        case 6u: { samples.coat.y = c.g; }
        case 7u: { samples.coat_normal = c.rgb * 2.0 - vec3<f32>(1.0); }
        case 8u: { samples.glass.x = c.r; }
        case 9u: { samples.glass.y = c.g; }
        case 10u: { samples.film.x = c.r; }
        case 11u: { samples.film.y = c.g; }
        case 12u: { samples.sheen = vec4<f32>(c.rgb, samples.sheen.a); }
        case 13u: { samples.sheen.a = c.a; }
        case 14u: {
            let flow = c.xy * 2.0 - vec2<f32>(1.0);
            samples.anisotropy.z = c.b;
            if dot(flow, flow) > 1e-6 {
                samples.anisotropy = vec3<f32>(normalize(flow), c.b);
            }
        }
        case 15u: { samples.specular.a = c.a; }
        case 16u: { samples.specular = vec4<f32>(c.rgb, samples.specular.a); }
        default: {}
        }
    }
    return samples;
}
