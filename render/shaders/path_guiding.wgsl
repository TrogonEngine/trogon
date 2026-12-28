// A guide is a bright point in world space, stored relative to its
// receiver for precision. Its importance fades. The point proposes a
// direction only. No radiance or visibility is carried to a new ray.
fn guide_at(px: vec2<i32>, old: bool) -> u32 {
    let first = select(30u, 32u, path_flag(PATH_INDIRECT));
    return path_at(first + 2u * path_bank(old), 2u, px);
}

fn guide_store(px: vec2<i32>, sample: vec4<f32>) {
    let at = guide_at(px, false);
    rt_out[at] = pack2x16float(sample.xy);
    rt_out[at + 1u] = pack2x16float(sample.zw);
}

fn guide_find(px: vec2<i32>, p: vec3<f32>) -> vec4<f32> {
    var best = vec4<f32>(0.0);
    if (!path_has_history()) { return best; }
    let here = path_surface(path_at(path_surfaces(false), 3u, px));
    let was = path_follow(px, p, here);
    let old = was.at;
    if (old.z <= 0.0) { return best; }
    let u = path_random(vec2<u32>(path_global(px)), 6111u);
    // Share discoveries along the surface, including during camera moves.
    for (var i = 0u; i < 6u; i++) {
        let a = 6.2831853 * u.x + 2.3999632 * f32(i);
        let offset = vec2<f32>(cos(a), sin(a)) * f32(i) * (1.0 + u.y);
        let q = vec2<i32>(floor(old.xy + offset));
        if (any(q < vec2<i32>(0)) || any(q >= path_old_size())) { continue; }
        let at = guide_at(q, true);
        let zw = unpack2x16float(path_word(at + 1u));
        let score = zw.y * 0.85;
        if (score <= max(best.w, 0.001)) { continue; }
        let s = path_surface(path_at(path_surfaces(true), 3u, q));
        let receiver = path_position(q, s.z, true);
        if (!path_same(here, s, was.world, receiver)) { continue; }
        let delta = receiver - p + vec3<f32>(unpack2x16float(path_word(at)), zw.x);
        if (dot(delta, here.n) < 0.12 * length(delta) + 0.001) { continue; }
        best = vec4<f32>(delta, score);
    }
    return best;
}

// cone_dir draws uniformly on a tangent disk before normalizing. Its
// density per steradian has a 1/cos^3 Jacobian. Cancel pi against the
// cosine density. Keep half the probability for the entire hemisphere.
const GUIDE_RADIUS: f32 = 0.10;
fn guide_weight(n: vec3<f32>, d: vec3<f32>, axis: vec3<f32>) -> f32 {
    let cosine = max(0.0, dot(n, d));
    let c = dot(axis, d);
    let r2 = GUIDE_RADIUS * GUIDE_RADIUS;
    var cone = 0.0;
    if (c > 0.0 && c*c*(1.0+r2) >= 1.0) {
        cone = 1.0 / (r2*c*c*c);
    }
    return 2.0 * cosine / max(cosine + cone, 1e-8);
}
