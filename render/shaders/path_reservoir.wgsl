// Choosing one local light for a surface out of many. Resampled importance
// sampling with reuse over time and space (Bitterli et al. 2020,
// Spatiotemporal reservoir resampling for real-time ray tracing with
// dynamic direct lighting). A sample is a light and a point on it. Its
// weight estimates the inverse of the chance to pick it, so the light it
// brings times its weight has the sum over all lights as its mean.
//
// The weights are the unbiased ones: a reservoir only counts if it could
// have held the chosen sample, that is if the light reaches its surface and
// the point is visible from there. The surfaces of the last frame are
// tested against this frame's scene. Something that moves between the two
// can therefore bias the first frames after it, a still scene cannot.
//
// A reservoir's first word has the light in bits 0 to 11, the frames it counts
// in 12 to 16 and the point in 20 to 31. The second is the weight. Bits 17 to 19
// of the first and the weight's lowest five hold the light channels that the
// surface is not in: only surfaces that the same lights reach can share.

struct PathPick {
    light: u32,
    point: vec2<f32>,
    weight: f32, // 0: none
};

// Reuse stops counting older frames here: a longer memory only correlates.
const PATH_MEMORY: f32 = 20.0;
const PATH_CANDIDATES: u32 = 8u;

// Zero for a light outside the channels of the surface taken last.
fn path_worth(s: PathLobes, k: u32, p: vec3<f32>) -> f32 {
    if (!hit_shares(shadow_mask(k))) { return 0.0; }
    let l = path_local(k, p, s);
    return path_luma(s.diffuse * l.diffuse + l.specular);
}

// The best of a few lights drawn from the packet's light picker, an alias
// table by power (Vose 1991). Its weight ignores shadows. A short list is
// weighed in full.
fn path_candidates(s: PathLobes, p: vec3<f32>, px: vec2<u32>, seed: u32, tries: u32) -> PathPick {
    let count = path_word(11u);
    var pick = PathPick(0u, vec2<f32>(0.0), 0.0);
    if (count == 0u) { return pick; }
    let all_lights = count <= tries;
    let n = min(count, tries);
    var total = 0.0;
    var worth = 0.0;
    var xi = path_random(px, seed).x;
    for (var j = 0u; j < n; j++) {
        var k = j;
        var inverse = 1.0;
        if (!all_lights) {
            let r = path_random(px, seed + 100u + 7u * j);
            let slot = min(u32(r.x * f32(count)), count - 1u);
            let at = PATH_LIGHTS + 4u * slot;
            k = select(path_word(at + 1u) & 0xffffu, slot, r.y < path_float(at));
            inverse = 1.0 / (path_float(PATH_LIGHTS + 4u * k + 2u) * f32(n));
        }
        let value = path_worth(s, k, p);
        let w = value * inverse;
        if (w <= 0.0) { continue; }
        total += w;
        let chance = w / total;
        if (xi < chance) {
            pick.light = k;
            worth = value;
            xi = xi / chance;
        } else {
            xi = (xi - chance) / max(1.0 - chance, 0.000001);
        }
    }
    if (worth > 0.0) {
        pick.point = (floor(path_random(px, seed + 1u) * 64.0) + 0.5) / 64.0;
        pick.weight = total / worth;
    }
    return pick;
}

fn path_forget(px: vec2<i32>) {
    if (!path_flag(PATH_REUSE)) { return; }
    let at = path_at(path_reservoirs(false), 2u, px);
    rt_out[at] = 0u;
    rt_out[at + 1u] = 0u;
}

fn path_open(k: u32, p: vec3<f32>, u: vec2<f32>) -> bool {
    // Only reject fully blocked candidates. Evaluate the spectral
    // transmittance once, on the selected sample in cs_direct.
    if (!light_shadows(k)) { return true; }
    let beam = path_light_point(k, p, u) - p;
    let extent = length(beam);
    if (extent <= 0.002) { return true; }
    let d = beam / extent;
    let reach = extent - 0.001;
    let mask = shadow_mask(k);
    let opaque = (rt_coverage[0] & 1u) == 0u;
    var distance = 0.0;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        let h = raw_trace(p+d*distance, d, reach-distance, opaque && mask == 0u);
        if (!h.hit) { break; }
        if (!excluded_blocker(h, mask) && !ref_shadowless(h)) {
            if (opaque || (ref_glass(h) == 0u && hit_coverage(h).x >= 1.0)) { return false; }
        }
        distance = past_hit(distance+h.t);
    }
    return true;
}

// The surface as kept for later frames. This frame's samples are weighed
// with the same reduced material, so that a reservoir means the same thing
// to the pixel that made it and to one that reuses it.
fn path_gray_lobes(s: PathSurface, p: vec3<f32>, eye: vec3<f32>) -> PathLobes {
    return path_lobes(s.n, normalize(eye - p), vec3<f32>(s.diffuse), vec3<f32>(s.f0), max(s.rough, 0.045));
}

fn path_resample(full: PathLobes, p: vec3<f32>, px: vec2<i32>, z: f32) -> PathPick {
    let upx = vec2<u32>(path_global(px));
    let seed = 16384u;
    if (path_word(11u) == 0u) { return PathPick(0u, vec2<f32>(0.0), 0.0); }
    let here = path_surface(path_at(path_surfaces(false), 3u, px));
    let s = path_gray_lobes(here, p, path_origin(px, false));
    var pick = path_candidates(s, p, upx, seed + 5u, PATH_CANDIDATES);
    var seen = pick.weight > 0.0;
    if (seen && !path_open(pick.light, p, pick.point)) {
        seen = false;
        pick.weight = 0.0;
    }
    if (!path_flag(PATH_REUSE)) { return pick; }

    var worth = 0.0;
    if (pick.weight > 0.0) { worth = path_worth(s, pick.light, p); }
    var total = worth * pick.weight;
    var mass = 1.0;
    var source = -1;
    // The same place in the last frame, then two pixels near it.
    var near: array<vec2<i32>, 3>;
    var share = vec3<f32>(0.0);
    let old = path_follow(px, p, here).at;
    let old_size = path_old_size();
    if (path_has_history() && old.z > 0.0) {
        for (var j = 0; j < 3; j++) {
            let r = path_random(upx, seed + 700u + u32(j));
            var q = vec2<i32>(floor(old.xy + (r - 0.5) * 0.98));
            if (j > 0) {
                let angle = 6.2831853 * r.x;
                q = vec2<i32>(floor(old.xy + vec2<f32>(cos(angle), sin(angle)) * (2.0 + 22.0 * sqrt(r.y))));
            }
            if (any(q < vec2<i32>(0)) || any(q >= old_size)) { continue; }
            let there = path_surface(path_at(path_surfaces(true), 3u, q));
            if (there.z <= 0.0 || abs(there.z - old.z) > 0.1 * path_scale(old.z, true) || there.kind != PATH_OPAQUE || dot(there.n, here.n) < 0.9 || abs(there.rough - here.rough) > 0.25) { continue; }
            let at = path_at(path_reservoirs(true), 2u, q);
            let tag = path_word(at);
            let kept = path_word(at + 1u);
            let m = f32((tag >> 12u) & 31u);
            if (m <= 0.0 || (((tag >> 17u) & 7u) | ((kept & 31u) << 3u)) != hit_unshared) { continue; }
            let k = tag & 4095u;
            // A light that changed takes its samples along.
            if (k >= path_word(11u) || (path_word(PATH_LIGHTS + 4u * k + 1u) & 0x80000000u) == 0u) { continue; }
            near[j] = q;
            share[j] = m;
            mass += m;
            let inverse = bitcast<f32>(kept & 0xffffffe0u);
            if (inverse <= 0.0) { continue; }
            let value = path_worth(s, k, p);
            let w = value * inverse * m;
            if (w <= 0.0) { continue; }
            total += w;
            if (path_random(upx, seed + 710u + u32(j)).x * total < w) {
                pick.light = k;
                pick.point = (vec2<f32>(f32((tag >> 20u) & 63u), f32(tag >> 26u)) + 0.5) / 64.0;
                worth = value;
                source = j;
            }
        }
    }
    pick.weight = 0.0;
    if (worth > 0.0 && (source < 0 || path_open(pick.light, p, pick.point))) {
        // Count the reservoirs that could have held this sample. The one it
        // came from evidently did.
        var able = 1.0;
        for (var j = 0; j < 3; j++) {
            if (share[j] <= 0.0) { continue; }
            if (j != source) {
                let there = path_surface(path_at(path_surfaces(true), 3u, near[j]));
                let away = path_origin(near[j], true);
                let ray = path_ray(vec2<f32>(near[j]), true);
                let v = -normalize(ray);
                let q = away + ray * there.z + (there.n + v) * (0.0004 * path_scale(there.z, true) + 0.0005);
                if (path_worth(path_gray_lobes(there, q, away), pick.light, q) <= 0.0) { continue; }
                if (!path_open(pick.light, q, pick.point)) { continue; }
            }
            able += share[j];
        }
        pick.weight = total / (worth * able);
    }
    let at = path_at(path_reservoirs(false), 2u, px);
    let cell = vec2<u32>(pick.point * 64.0);
    rt_out[at] = pick.light | (u32(min(mass, PATH_MEMORY)) << 12u) | ((hit_unshared & 7u) << 17u) | (cell.x << 20u) | (cell.y << 26u);
    rt_out[at + 1u] = (bitcast<u32>(pick.weight) & 0xffffffe0u) | (hit_unshared >> 3u);
    return pick;
}

// Whether the eye's ray meets glass before the opaque scene.
fn path_glass_ahead(o: vec3<f32>, d: vec3<f32>, reach: f32) -> bool {
    var distance = 0.0;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        let h = raw_trace(o + d * distance, d, reach - distance, false);
        if (!h.hit) { return false; }
        let cover = hit_coverage(h);
        if (cover.x > 0.0) {
            if (ref_glass(h) != 0u) { return true; }
            if (cover.y >= 0.0) { return false; }
        }
        distance = past_hit(distance + h.t);
    }
    return false;
}
