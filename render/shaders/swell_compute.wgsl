// Fixed refracted grid, eight bands per vertex. The host reduces the time
// phase in double precision, even when the packet origin is far from zero.
@group(0) @binding(0) var<storage, read> swell_grid: array<vec4<f32>>;
@group(0) @binding(1) var<storage, read> swell_frame: array<vec4<f32>>;
@group(0) @binding(2) var<storage, read_write> swell_mesh: array<f32>;

// Each hull leaves a travelling wedge and a sequence of circular
// impacts. The finite footprint avoids evaluating 5 exponentials per
// impulse across the entire bay. The centre also contributes foam.
fn swell_wake(p: vec2<f32>, a: vec4<f32>, b: vec4<f32>) -> vec2<f32> {
    var q = length(p) - 1.4 * b.y;
    var fade = b.y * 0.9;
    if (b.z > 0.1) {
        let behind = -dot(p, a.zw) / b.z;
        if (behind < 0.0 || behind > b.z * b.y + 2.0 * b.x) { return vec2<f32>(0.0); }
        // Project onto the transverse axis directly. Subtracting two
        // squared lengths loses the narrow crest at the centreline.
        q = abs(p.x * a.w - p.y * a.z) / b.z - 0.35 * behind;
        fade = behind / (4.0 * b.x + b.z);
    }
    q /= b.x;
    if (abs(q) >= 4.0) { return vec2<f32>(0.0); }
    let env = exp(-q*q - fade);
    let slope = b.w * env / b.x;
    return vec2<f32>(b.w * cos(4.0 * q) * env, slope * slope);
}

@compute @workgroup_size(64)
fn cs_swell(@builtin(global_invocation_id) id: vec3<u32>) {
    let info = swell_frame[0];
    if (id.x >= u32(info.x)) { return; }
    let k = id.x * 12u;
    let base = id.x * 17u;
    let pos = swell_grid[base];
    let centre = swell_frame[17u].xyz;
    var level = centre.y;
    var near = vec4<f32>(centre.y);
    var churn = 0.0;
    let dx = vec2<f32>(0.05, 0.0);
    for (var j = 0u; j < u32(info.z); j++) {
        let a = swell_frame[18u + 3u*j];
        let world = pos.xy + centre.xz;
        let v = world - a.xy;
        let reach = swell_frame[20u + 3u*j].x;
        if (max(abs(v.x), abs(v.y)) > reach) { continue; }
        let b = swell_frame[19u + 3u*j];
        let wake = swell_wake(v, a, b);
        level += wake.x;
        churn += wake.y;
        near += vec4<f32>(swell_wake((world+dx)-a.xy, a, b).x, swell_wake((world-dx)-a.xy, a, b).x,
                          swell_wake((world+dx.yx)-a.xy, a, b).x, swell_wake((world-dx.yx)-a.xy, a, b).x);
    }
    let change = level - centre.y;
    let depth = select(60.0, level - swell_mesh[k+6u], info.w > 0.0);
    let amount = clamp(0.14 + depth * 0.53, 0.025, 1.0) * pos.z;
    var y = 0.0;
    var shift = vec2<f32>(0.0);
    var slope = vec2<f32>(0.0);
    var compression = vec3<f32>(0.0);
    var trail = 0.0;
    for (var i = 0u; i < 8u; i++) {
        let phase = swell_frame[1u+i];
        let lag = swell_frame[9u+i];
        let band = swell_grid[base+1u+2u*i];
        let scale = swell_grid[base+2u+2u*i];
        let s = band.x * phase.y + band.y * phase.x;
        let c = band.y * phase.y - band.x * phase.x;
        let h = phase.z * amount * scale.y;
        let grad = h * scale.x;
        y += h * s;
        shift += band.zw * h * c * info.y;
        slope += band.zw * grad * c;
        compression += grad * s * info.y * band.zwz * band.zww;
        trail += grad * (s * lag.x + c * lag.y) * info.y;
    }
    if (y < 0.0 && depth < 12.0) {
        let q = y / max(0.035, depth * 0.77);
        let factor = inverseSqrt(1.0 + q*q);
        y *= factor;
        slope *= factor * factor * factor;
    }
    y += change;
    slope += (near.xz - near.yw) / 0.1;
    trail += min(0.31, 2.4 * sqrt(churn));
    let xx = 1.0 - compression.x;
    let zz = 1.0 - compression.y;
    let xz = compression.z;
    swell_mesh[k] = pos.x + shift.x;
    swell_mesh[k+1u] = y;
    swell_mesh[k+2u] = pos.y + shift.y;
    swell_mesh[k+3u] = -zz * slope.x - xz * slope.y;
    swell_mesh[k+4u] = xx * zz - xz * xz;
    swell_mesh[k+5u] = -xx * slope.y - xz * slope.x;
    swell_mesh[k+6u] = depth - change;
    swell_mesh[k+7u] = change;
    swell_mesh[k+8u] = trail;
    swell_mesh[k+9u] = pos.x;
    swell_mesh[k+10u] = pos.y;
    // Keep the signed contact distance computed by the host callback.
}
