// Reuse cosine samples in their original unit square. Transporting the
// sample in this domain rotates it to the new receiver's tangent frame,
// with the same cosine density even when the normals differ. The sample
// index is implicit in the source pixel and frame. Only the fresh path's
// score is kept. Replaying a replay would need its full ancestry.
struct IndirectPick {
    source: vec2<u32>,
    weight: f32,
};

fn indirect_at(px: vec2<i32>, old: bool) -> u32 {
    return path_at(30u + path_bank(old), 1u, px);
}

fn indirect_pick(px: vec2<i32>) -> IndirectPick {
    var pick = IndirectPick(vec2<u32>(0u), 0.0);
    if (!path_has_history()) { return pick; }
    let here = path_surface(path_at(path_surfaces(false), 3u, px));
    let p = path_position(px, here.z, false);
    let was = path_follow(px, p, here);
    let old = was.at;
    if (old.z <= 0.0) { return pick; }
    let id = vec2<u32>(path_global(px));
    var count = 0.0;
    var total = 0.0;
    // The reprojected sample and seven neighbours on a rotating spiral.
    let rotation = 6.2831853 * path_random(id, 5300u).x;
    for (var i = 0u; i < 8u; i++) {
        let angle = rotation + 2.3999632 * f32(i);
        let delta = vec2<f32>(cos(angle), sin(angle)) * (1.25 * f32(i));
        let q = vec2<i32>(floor(old.xy + delta));
        if (any(q < vec2<i32>(0)) || any(q >= path_old_size())) { continue; }
        let score = path_float(indirect_at(q, true));
        if (score <= 0.0) { continue; }
        let there = path_surface(path_at(path_surfaces(true), 3u, q));
        if (there.z <= 0.0 || abs(there.z - old.z) > 0.1 * path_scale(old.z, true)) { continue; }
        if (!path_same(here, there, was.world, path_position(q, there.z, true))) { continue; }
        count += 1.0;
        total += score;
        if (path_random(id, 5320u + i).x * total < score) {
            pick.source = vec2<u32>(path_global(q));
            pick.weight = score;
        }
    }
    // Conditional on the candidates, compensate for selecting one of
    // them with probability score / total. Even a black path has support
    // if an occluder moves or the lighting changes.
    if (count > 0.0) { pick.weight = total / (count * pick.weight); }
    return pick;
}
