// The solver expresses displacement in its moving lattice. Reading the
// previous light at c-delta handles bulk translation of the simulation
// box as well as advection of the gas inside it.
fn plume_motion(i: u32, c: vec3<f32>) -> vec3<f32> {
    let n = plumes.items[i].bricks.w;
    let base = min(vec3<u32>(c), vec3<u32>(n - 2u));
    let f = c - vec3<f32>(base);
    var delta = vec3<f32>(0.0);
    for (var k = 0u; k < 8u; k++) {
        let step = vec3<u32>(k & 1u, (k >> 1u) & 1u, k >> 2u);
        let v = base + step;
        let w = select(1.0 - f, f, step == vec3<u32>(1u));
        let at = plumes.items[i].motion.x + 2u*(v.x + n*(v.y + n*v.z));
        let d = vec3<f32>(unpack2x16float(plume_pool[at]), unpack2x16float(plume_pool[at + 1u]).x);
        delta += d * (w.x*w.y*w.z);
    }
    return delta;
}
