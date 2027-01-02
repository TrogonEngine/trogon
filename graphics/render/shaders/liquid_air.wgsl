// Air lives in a separate tail of the position and velocity arrays.
// These slots never enter the liquid sorting or pressure constraints.
@compute @workgroup_size(64)
fn cs_liquid_clear_air(@builtin(global_invocation_id) id: vec3<u32>) {
    if (id.x >= u32(liquid.froth.w)) { return; }
    place[liquid.count.y + id.x] = vec4<f32>(0.0,0.0,0.0,-1.0);
}

// Use the last pressure solution for the water velocity field. Pop at
// an upward-facing free surface and deposit foam on its nearest particle.
@compute @workgroup_size(64)
fn cs_liquid_rise(@builtin(global_invocation_id) id: vec3<u32>) {
    let capacity = u32(liquid.froth.w);
    if (id.x >= capacity) { return; }
    let i = liquid.count.y + id.x;
    let base = liquid.field_size.w;
    let now = place[i];
    if (now.w >= 0.0 && !liquid_gone(now.xyz)) {
        let c = liquid_cell(now.xyz);
        let up = -normalize(liquid.gravity.xyz);
        var near = liquid.kernel.x * liquid.kernel.x;
        var closest = 0u;
        var density = 0.0;
        var water = vec3<f32>(0.0);
        var free = 0.0;
        for (var k = 0u; k < 9u; k++) {
            let row = liquid_row(c, k);
            for (var j = row.x; j < row.y; j++) {
                let d = now.xyz - guess[j].xyz;
                let w = liquid_near(d);
                if (w <= 0.0) { continue; }
                density += w;
                water += w * (guess[j].xyz - old_place[j].xyz);
                free += w * dot(d,up);
                if (dot(d,d) < near) {
                    near = dot(d,d);
                    closest = j;
                }
            }
        }
        let prev = speed[i];
        let dt = liquid.step.x;
        let age = prev.w + dt;
        let drift = water / max(1e-8,density*dt);
        let terminal = sqrt(length(liquid.gravity.xyz) * liquid.lo.w * 0.45);
        let v = mix(prev.xyz, drift + terminal * up, 1.0-exp(-dt*12.0));
        if (density > 0.05 && density < 0.84 && free > 0.01*liquid.kernel.x &&
            age > 0.08 && dot(v,up) > 0.0) {
            atomicAdd(&cells[base + 2u + capacity + closest], 1u);
        } else if (density > 0.05 && age < 4.0) {
            let shift = v * min(dt, liquid.lo.w / max(length(v),1e-6));
            place[i] = vec4<f32>(liquid_push(now.xyz + shift), now.w);
            speed[i] = vec4<f32>(v, age);
            return;
        }
    }
    place[i] = vec4<f32>(0.0,0.0,0.0,-1.0);
    let free = atomicAdd(&cells[base], 1u);
    atomicStore(&cells[base + 2u + free], id.x);
}
