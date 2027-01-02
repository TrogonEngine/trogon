// Compare actual midpoint illumination to its coarse estimate. The
// midpoint catches thin beams that pass between all eight coarse taps.
// Also cover steep nearly linear gradients near the edge of a shadow.
@compute @workgroup_size(64)
fn cs_plume_mark(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.y;
    let n = plumes.count.z;
    if (i >= plumes.count.x || id.x >= n*n*n) { return; }
    let at = plumes.scatter.y + i * plumes.scatter.w + id.x;
    if (plumes.scatter.z == n*n*n) {
        plume_light[at] = 7u;
        return;
    }
    let cell = vec3<u32>(id.x % n, (id.x / n) % n, id.x / (n*n));
    let c = min(vec3<f32>(cell) + 0.5, vec3<f32>(f32(n - 1u))) / f32(n - 1u) * plumes.items[i].lattice.xyz;
    let estimate = plume_coarse(i, c);
    let direct = plume_direct(plume_place(i, c), 0.5);
    let corner = plumes.items[i].place.z + id.x*2u;
    let glow = plume_unpack(plume_light[corner + 1u]);
    let shade = plume_light[corner];
    let sky = f32(shade >> 16u) / 65535.0;
    let sun = f32(shade & 65535u) / 65535.0;
    let deviation = abs(direct.glow - estimate.glow) + 0.2 * abs(estimate.glow - glow);
    let scale = 0.02 + max(estimate.glow, direct.glow);
    let d = deviation / scale;
    let solar = abs(direct.sun - estimate.sun) + 0.2 * abs(estimate.sun - sun);
    let ambient = abs(direct.sky - estimate.sky) + 0.2 * abs(estimate.sky - sky);
    let priority = max(max(solar, ambient), max(d.x, max(d.y, d.z)));
    plume_light[at] = u32(clamp(floor(log2(max(priority, 1e-6))) + 8.0, 0.0, 7.0));
}

// One workgroup per volume. Count seven priority classes per lane,
// prefix by priority then lane, and assign stable, disjoint addresses.
// The parent grid is always 24^3 and divides evenly into 64 stripes.
var<workgroup> plume_bins: array<u32, 512>;

@compute @workgroup_size(64)
fn cs_plume_compact(@builtin(workgroup_id) group: vec3<u32>, @builtin(local_invocation_index) lane: u32) {
    let n = plumes.count.z;
    let count = n*n*n;
    let first = plumes.scatter.y + group.y * plumes.scatter.w;
    for (var j = 0u; j < 8u; j++) {
        plume_bins[j*64u + lane] = 0u;
    }
    for (var j = lane; j < count; j += 64u) {
        let level = plume_light[first + j];
        let slot = level * 64u + lane;
        plume_bins[slot] += 1u;
    }
    workgroupBarrier();
    if (lane == 0u) {
        var allocated = 0u;
        for (var level = 7u; level > 0u; level--) {
            for (var j = 0u; j < 64u; j++) {
                let slot = level * 64u + j;
                let size = plume_bins[slot];
                plume_bins[slot] = allocated;
                allocated += size;
            }
        }
    }
    workgroupBarrier();
    for (var j = lane; j < count; j += 64u) {
        let level = plume_light[first + j];
        let slot = level * 64u + lane;
        let index = plume_bins[slot];
        plume_bins[slot] += 1u;
        plume_light[first + j] = select(0u, first + count + 14u*index, level > 0u && index < plumes.scatter.z);
    }
}

@compute @workgroup_size(64)
fn cs_plume_refine(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.y;
    let n = plumes.count.z;
    let index = id.x / 7u;
    if (i >= plumes.count.x || index >= n*n*n) { return; }
    let at = plume_light[plumes.scatter.y + i*plumes.scatter.w + index];
    if (at == 0u) { return; }
    let cell = vec3<u32>(index % n, (index / n) % n, index / (n*n));
    let part = 1u + id.x % 7u;
    let offset = vec3<u32>(part & 1u, (part >> 1u) & 1u, part >> 2u);
    if (any(cell + offset >= vec3<u32>(n))) { return; }
    let c = (vec3<f32>(cell) + 0.5 * vec3<f32>(offset)) / f32(n - 1u) * plumes.items[i].lattice.xyz;
    let estimate = plume_coarse(i, c);
    let direct = plume_direct(plume_place(i, c), 0.5);
    let delta = direct.glow - estimate.glow;
    let sun = u32((direct.sun - estimate.sun + 1.0)*8191.0 + 0.5);
    let sky = u32((direct.sky - estimate.sky + 1.0)*8191.0 + 0.5);
    let signs = select(vec3<u32>(0u), vec3<u32>(1u, 2u, 4u), delta < vec3<f32>(0.0));
    let to = at + 2u*(part - 1u);
    plume_light[to] = sun | (sky << 14u) | ((signs.x | signs.y | signs.z) << 28u);
    plume_light[to + 1u] = plume_pack(abs(delta));
}
