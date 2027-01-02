#include "plume_motion.wgsl"

// Keep history only where the advected gas and the current lighting
// agree. Abrupt changes such as switching a lamp off reject its entire
// RGB history. Sun and ambient transmission are independent.
@compute @workgroup_size(64)
fn cs_plume_filter(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.y;
    let n = plumes.count.z;
    if (i >= plumes.count.x || id.x >= n*n*n) { return; }
    let motion = plumes.items[i].motion;
    if (motion.y == 0u) { return; }
    let cell = vec3<u32>(id.x % n, (id.x / n) % n, id.x / (n*n));
    let size = plumes.items[i].lattice.xyz;
    let c = vec3<f32>(cell) / f32(n-1u) * size;
    var moved = vec3<f32>(0.0);
    if (motion.x != 0u) { moved = plume_motion(i,c); }
    let prev = (c - moved) / size;
    if (any(prev < vec3<f32>(0.0)) || any(prev > vec3<f32>(1.0))) { return; }
    let p = prev * f32(n-1u);
    let base = min(vec3<u32>(p), vec3<u32>(n - 2u));
    let f = p - vec3<f32>(base);
    var old = vec3<f32>(0.0);
    var visible = vec2<f32>(0.0);
    var gas = vec2<f32>(0.0);
    for (var k = 0u; k < 8u; k++) {
        let step = vec3<u32>(k & 1u, (k >> 1u) & 1u, k >> 2u);
        let v = base + step;
        let w = select(1.0 - f, f, step == vec3<u32>(1u));
        let weight = w.x*w.y*w.z;
        let at = motion.y + 3u*(v.x + n*(v.y + n*v.z));
        let bits = plume_light[at];
        visible += weight * vec2<f32>(f32(bits & 65535u), f32(bits >> 16u)) / 65535.0;
        old += weight * plume_unpack(plume_light[at+1u]);
        gas += weight * unpack2x16float(plume_light[at+2u]);
    }
    let now = plume_at(i,c).value.xy;
    let change = abs(gas-now) / (vec2<f32>(0.012,0.025) + 0.2*max(gas,now));
    let keep = bitcast<f32>(motion.w) * (1.0 - smoothstep(0.2,1.0,max(change.x,change.y)));
    if (keep <= 0.0) { return; }
    let at = plumes.items[i].place.z + 2u*id.x;
    let bits = plume_light[at];
    let sky = vec2<f32>(f32(bits & 65535u), f32(bits >> 16u)) / 65535.0;
    let light = plume_unpack(plume_light[at+1u]);
    let shaded = mix(sky, visible, keep * (1.0 - smoothstep(vec2<f32>(0.03),vec2<f32>(0.15),abs(sky-visible))));
    let relative = abs(light-old) / max(vec3<f32>(1e-6),max(light,old));
    let weight = keep * (1.0 - smoothstep(0.08,0.24,max(relative.x,max(relative.y,relative.z))));
    plume_light[at] = u32(65535.0*shaded.x+0.5) | (u32(65535.0*shaded.y+0.5) << 16u);
    plume_light[at+1u] = plume_pack(mix(light,old,weight));
}

// Separate dispatch so that a box can move to a different slot without
// overwriting another box's previous lighting while it is being read.
@compute @workgroup_size(64)
fn cs_plume_remember(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.y;
    let n = plumes.count.z;
    if (i >= plumes.count.x || id.x >= n*n*n) { return; }
    let motion = plumes.items[i].motion;
    if (motion.z == 0u) { return; }
    let cell = vec3<u32>(id.x % n, (id.x / n) % n, id.x / (n*n));
    let c = vec3<f32>(cell) / f32(n-1u) * plumes.items[i].lattice.xyz;
    let at = plumes.items[i].place.z + 2u*id.x;
    let dst = motion.z + 3u*id.x;
    plume_light[dst] = plume_light[at];
    plume_light[dst+1u] = plume_light[at+1u];
    plume_light[dst+2u] = pack2x16float(plume_at(i,c).value.xy);
}
