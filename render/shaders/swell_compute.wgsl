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

// See WaterlineHull.Distance. Four vec4s per hull, after the wakes.
fn swell_contact(world: vec2<f32>, base: u32) -> f32 {
    let pose = swell_frame[base];
    let shape = swell_frame[base+1u];
    let p = world - pose.xy;
    if (shape.w > 0.0 && max(abs(p.x), abs(p.y)) > shape.w) { return 3.0; }
    let along = dot(p, pose.zw);
    let beyond = abs(along) - shape.x;
    if (beyond * shape.y >= 3.0) { return 3.0; }
    let u = clamp(along / shape.x, -1.0, 1.0);
    let c = swell_frame[base + select(3u, 2u, u < 0.0)];
    let width = shape.z + u*(c.x + u*(c.y + u*(c.z + u*c.w)));
    let side = abs(p.y*pose.z - p.x*pose.w) - width;
    if (beyond > 0.0 && side > 0.0) { return shape.y * length(vec2<f32>(beyond,side)); }
    let slope = (c.x + u*(2.0*c.y + u*(3.0*c.z + 4.0*u*c.w))) / shape.x;
    return shape.y * max(beyond, side / sqrt(1.0 + slope*slope));
}

// C1 interpolation of random complex amplitudes in the traveling
// packet frame. The host uses the same mixer for spray and buoyancy.
fn packet_cell(cell: vec2<u32>, key: u32) -> vec2<f32> {
    var x = ((cell.x & 65535u) | (cell.y << 16u)) ^ key;
    x = (x ^ (x >> 16u)) * 0x7feb352du;
    x = (x ^ (x >> 15u)) * 0x846ca68bu;
    x = x ^ (x >> 16u);
    return vec2<f32>(f32(x & 65535u), f32(x >> 16u));
}

fn packet_at(uv: vec2<f32>, key: u32) -> vec2<f32> {
    let index = bitcast<vec2<u32>>(vec2<i32>(floor(uv)));
    let t = fract(uv);
    let f = t*t*(3.0-2.0*t);
    let a = mix(packet_cell(index,key), packet_cell(index+vec2<u32>(1u,0u),key),f.x);
    let b = mix(packet_cell(index+vec2<u32>(0u,1u),key), packet_cell(index+vec2<u32>(1u),key),f.x);
    return vec2<f32>(0.21,-0.90)+mix(a,b,f.y)*vec2<f32>(1.44/65535.0,1.80/65535.0);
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
    let hulls = swell_frame[17u].w;
    var bed = pos.w;
    if (hulls < 0.0) { bed = swell_mesh[k+6u]; }
    let depth = select(60.0, level - bed, info.w > 0.0);
    var amount = clamp(0.14 + depth * 0.53, 0.025, 1.0) * pos.z;
    var sharp = 0.0;
    if swell_frame[1u].w > 0.5 {
        amount = smoothstep(-0.17,0.0,depth)*(0.422+0.798*smoothstep(0.0,0.39,depth)-0.22*smoothstep(0.39,1.27,depth))*pos.z;
        sharp = 0.175*(1.0-smoothstep(0.0,1.68,depth));
    }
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
        var s = band.x * phase.y + band.y * phase.x;
        var c = band.y * phase.y - band.x * phase.x;
        var h = phase.z * amount * scale.y;
        if swell_frame[1u].w > 0.5 {
            let env = packet_at(scale.zw + lag.zw, u32(phase.w)-1u);
            let amp = length(env);
            let pair = (vec2<f32>(s,c)*env.x+vec2<f32>(c,-s)*env.y)/amp;
            s = pair.x;
            c = pair.y;
            h *= amp;
        }
        let grad = h * scale.x;
        y += h * (s+sharp*(2.0*s*s-1.0-1.36*s*c));
        shift += band.zw * h * c * info.y;
        slope += band.zw * grad * (c+sharp*(4.0*s*c-1.36*(c*c-s*s)));
        compression += grad * s * info.y * band.zwz * band.zww;
        trail += grad * (s * lag.x + c * lag.y) * info.y;
    }
    if (y < 0.0 && depth < 12.0) {
        let q = y / select(max(0.035, depth * 0.77), 0.086+max(0.0,depth)*0.70, swell_frame[1u].w > 0.5);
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
    if (hulls >= 0.0) {
        var edge = 3.0;
        let start = 18u + 3u*u32(info.z);
        for (var i = 0u; i < u32(hulls); i++) {
            edge = min(edge, swell_contact(centre.xz + pos.xy + shift, start + 4u*i));
        }
        swell_mesh[k+11u] = max(-3.0, edge);
    }
}
