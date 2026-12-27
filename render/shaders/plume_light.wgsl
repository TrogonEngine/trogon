// Lights the volumes by a coarse grid over each: how much sun and sky get
// there through all of them, and the light of lamps and glowing volumes.
// The local shadow addresses and resident pages belong to the view.
#include "plume_shadows_compute.wgsl"
#include "local_shadow_face.wgsl"
#include "volume_shadow.wgsl"
#include "plume_compute.wgsl"
#include "plume_sample.wgsl"
#include "plume_lit.wgsl"
#include "world_trace.wgsl"

const PLUME_BLOCKS: u32 = 4u; // emitters along a side of a volume

fn fire_energy(i:u32,k:u32)->vec3<f32>{
    let p=plumes.items[i].place.w+k*4u;
    return vec3<f32>(bitcast<f32>(plume_light[p]),bitcast<f32>(plume_light[p+1u]),bitcast<f32>(plume_light[p+2u]));
}

// Find the deepest valley between two maxima of the live emission
// projected onto the three local axes. A continuous or uniform source
// keeps its single centroid. Each block contributes to exactly one lamp.
@compute @workgroup_size(16)
fn cs_plume_fire(@builtin(local_invocation_index) i:u32) {
    if i>=plumes.count.x {return;}
    let slots=frame.fire_slots[i/4u][i%4u];
    if slots==0u {return;}
    let lum=vec3<f32>(0.2126,0.7152,0.0722);
    var split=3u;
    if (slots>>16u)!=0u {
        var profile:array<vec4<f32>,3>;
        for(var k=0u;k<64u;k++){
            let e=dot(fire_energy(i,k),lum);
            profile[0][k%4u]+=e;
            profile[1][(k/4u)%4u]+=e;
            profile[2][k/16u]+=e;
        }
        var best=0.0;
        for(var axis=0u;axis<3u;axis++){
            let v=profile[axis];
            let valley=min(max(v.x,v.y),max(v.z,v.w))-1.25*min(v.y,v.z);
            if valley>best {best=valley;split=axis;}
        }
    }
    var power:array<vec3<f32>,2>;
    var center:array<vec3<f32>,2>;
    for(var k=0u;k<64u;k++){
        let energy=fire_energy(i,k);
        let cell=vec3<f32>(vec3<u32>(k%4u,(k/4u)%4u,k/16u))+0.5;
        let second=(split==0u && cell.x>2.0) || (split==1u && cell.y>2.0) || (split==2u && cell.z>2.0);
        let part=select(0u,1u,second);
        center[part]+=cell*dot(energy,lum);
        power[part]+=energy;
    }
    for(var part=0u;part<2u;part++){
        let slot=(slots>>(16u*part))&65535u;
        if slot==0u {continue;}
        let j=slot-1u;
        let point=plume_place(i,center[part]*plumes.items[i].lattice.xyz/(4.0*max(dot(power[part],lum),1e-8)));
        let range=fire_lights[j].position_range.w;
        fire_lights[j].position_range=vec4<f32>(point,range);
        // A unique visibility table per light. Water reflects the actual
        // volume, so neither light should receive a second specular glint.
        fire_lights[j].color_shadow=vec4<f32>(power[part]/12.56637,-2.0-f32(2u*i+part));
    }
}

// What each of 64 blocks of a volume gives off, with its mean opacity.
@compute @workgroup_size(64)
fn cs_plume_glow(@builtin(local_invocation_index) k: u32, @builtin(workgroup_id) group: vec3<u32>) {
    let i = group.x;
    if (i >= plumes.count.x) { return; }
    let block = vec3<f32>(vec3<u32>(k % 4u, (k / 4u) % 4u, k / 16u));
    let size = plumes.items[i].lattice.xyz / f32(PLUME_BLOCKS);
    var sum = vec3<f32>(0.0);
    for (var s = 0u; s < 216u; s++) {
        let at = (vec3<f32>(vec3<u32>(s % 6u, (s / 6u) % 6u, s / 36u)) + 0.5) / 6.0;
        sum += plume_glow(i, plume_at(i, (block + at) * size).value);
    }
    let a = plume_place(i, vec3<f32>(0.0));
    let span = vec3<f32>(distance(a, plume_place(i, vec3<f32>(size.x, 0.0, 0.0))), distance(a, plume_place(i, vec3<f32>(0.0, size.y, 0.0))),
                         distance(a, plume_place(i, vec3<f32>(0.0, 0.0, size.z))));
    sum *= span.x * span.y * span.z / 216.0;
    let to = plumes.items[i].place.w + 4u * k;
    plume_light[to] = bitcast<u32>(sum.x);
    plume_light[to + 1u] = bitcast<u32>(sum.y);
    plume_light[to + 2u] = bitcast<u32>(sum.z);
    plume_light[to + 3u] = bitcast<u32>(max(span.x, max(span.y, span.z)));
}

fn plume_pack(c: vec3<f32>) -> u32 {
    // Nine bits each and a shared exponent of five.
    let v = clamp(c, vec3<f32>(0.0), vec3<f32>(65408.0));
    let top = max(v.x, max(v.y, v.z));
    if (top < 1e-5) { return 0u; }
    let e = clamp(i32(floor(log2(top))) + 16, 0, 31);
    let scale = exp2(f32(e - 24));
    let m = min(vec3<u32>(v / scale + 0.5), vec3<u32>(511u));
    return m.x | (m.y << 9u) | (m.z << 18u) | (u32(e) << 27u);
}

fn plume_direct(p: vec3<f32>, jitter: f32) -> PlumeLight {
    var sun = 0.0;
    if (plumes.sun.w > 0.0) { sun = exp(-plume_depth(p, plumes.sun.xyz, 1e6, 20.0, jitter)); }
    var sky = 0.4 * exp(-plume_depth(p, vec3<f32>(0.0, 1.0, 0.0), 1e6, 8.0, jitter));
    for (var k = 0u; k < 4u; k++) {
        var side = vec2<f32>(0.62, 0.62);
        if ((k & 1u) != 0u) { side.x = -side.x; }
        if ((k & 2u) != 0u) { side.y = -side.y; }
        sky += 0.15 * exp(-plume_depth(p, vec3<f32>(side.x, 0.48, side.y), 1e6, 6.0, jitter));
    }

    var glow = vec3<f32>(0.0);
    for (var k = 0u; k < plumes.count.y; k++) {
        let lamp = plumes.lamps[k];
        let delta = lamp.position.xyz - p;
        let d2 = max(0.04, dot(delta, delta));
        let f = d2 / (lamp.position.w * lamp.position.w);
        if (f >= 1.0) { continue; }
        let d = sqrt(d2);
        var window = 1.0 - f * f;
        if (lamp.direction.w >= -1.0) {
            window *= clamp((dot(-delta / d, lamp.direction.xyz) - lamp.direction.w) * lamp.color.w, 0.0, 1.0);
        }
        if (window <= 0.0) { continue; }
        var visible = 1.0;
        let address = frame.plume_slots[k/4u][k%4u];
        if address>0u {
            let spot = vec4<f32>(lamp.direction.xyz,select(0.0,1.0,lamp.direction.w>=-1.0));
            let face = local_shadow_face(-delta,spot,lamp.direction.w);
            visible = fog_map(address-1u+face,p);
        }
        glow += visible * lamp.color.rgb * (0.25 * window * window / d2 * exp(-plume_depth(p, delta / d, d, 10.0, jitter)));
    }
    // The default approximates repeated scattering with weaker attenuation.
    // Use the full optical depth when tracing a second event explicitly.
    let attenuation = select(0.35, 1.0, plumes.count.w != 0u);
    for (var j = 0u; j < plumes.count.x; j++) {
        if (all(plumes.items[j].emission == vec4<f32>(0.0))) { continue; }
        for (var k = 0u; k < 64u; k++) {
            let at = plumes.items[j].place.w + 4u * k;
            let power = vec3<f32>(bitcast<f32>(plume_light[at]), bitcast<f32>(plume_light[at + 1u]), bitcast<f32>(plume_light[at + 2u]));
            if (all(power <= vec3<f32>(1e-6))) { continue; }
            let block = (vec3<f32>(vec3<u32>(k % 4u, (k / 4u) % 4u, k / 16u)) + 0.5) * plumes.items[j].lattice.xyz / f32(PLUME_BLOCKS);
            let delta = plume_place(j, block) - p;
            let size = bitcast<f32>(plume_light[at + 3u]);
            let d2 = max(dot(delta, delta), 0.2 * size * size);
            let d = sqrt(d2);
            if frame.hair_info.w!=0u && dot(delta,delta)>0.00001 {
                let reach=length(delta);
                if world_trace(frame.hair_info.w,p,delta/reach,reach,true).w<reach {continue;}
            }
            glow += power / (12.566 * d2) * exp(-attenuation * plume_depth(p, delta / d, d, 3.0, 0.5));
        }
    }
    return PlumeLight(sun, min(sky, 1.0), glow);
}

@compute @workgroup_size(64)
fn cs_plume_light(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.y;
    let n = plumes.count.z;
    if (i >= plumes.count.x || id.x >= n * n * n) { return; }
    let cell = vec3<u32>(id.x % n, (id.x / n) % n, id.x / (n * n));
    let c = vec3<f32>(cell) / f32(n - 1u) * plumes.items[i].lattice.xyz;
    let jitter = 0.25 + 0.5 * f32((cell.x + cell.y + cell.z) & 1u);
    let light = plume_direct(plume_place(i, c), jitter);
    let to = plumes.items[i].place.z + 2u * id.x;
    plume_light[to] = u32(light.sun * 65535.0 + 0.5) | (u32(light.sky * 65535.0 + 0.5) << 16u);
    plume_light[to + 1u] = plume_pack(light.glow);
    if (plumes.count.w != 0u) {
        // Keep a separate, immutable grid of extinction and source function.
        // Only the density scatters. Hot soot also absorbs incident light.
        let at = plumes.count.w + 2u * (i * n * n * n + id.x);
        let value = plume_at(i, c).value;
        let extinction = plume_extinction(i, value);
        let fraction = plumes.items[i].range.x * value.x / max(extinction, 1e-8);
        plume_light[at] = bitcast<u32>(extinction);
        plume_light[at + 1u] = plume_pack(light.glow * plumes.items[i].albedo.rgb * fraction);
    }
}

#include "plume_refine.wgsl"
#include "plume_history.wgsl"

// Interpolate extinction and source times extinction together. Otherwise
// glowing nodes can light the empty side of a density discontinuity.
fn plume_incident(i: u32, p: vec3<f32>, alternate: bool) -> vec4<f32> {
    let n = plumes.count.z;
    let c = clamp(plume_cells(i, p) / plumes.items[i].lattice.xyz, vec3<f32>(0.0), vec3<f32>(1.0)) * f32(n - 1u);
    let base = min(vec3<u32>(c), vec3<u32>(n - 2u));
    let f = c - vec3<f32>(base);
    var sum = vec4<f32>(0.0);
    for (var k = 0u; k < 8u; k++) {
        let corner = vec3<u32>(k & 1u, (k >> 1u) & 1u, k >> 2u);
        let w = select(1.0 - f, f, corner == vec3<u32>(1u));
        let v = base + corner;
        let index = v.x + n * (v.y + n * (v.z + n * i));
        let at = plumes.count.w + 2u * index;
        let sigma = bitcast<f32>(plume_light[at]);
        let src = select(at + 1u, plumes.scatter.x + index, alternate);
        sum += vec4<f32>(plume_unpack(plume_light[src]), 1.0) * (w.x * w.y * w.z * sigma);
    }
    return sum;
}

// March only occupied intervals, splitting at every box boundary. In a
// shared interval add optical coefficients before applying transmission.
fn plume_gather(origin: vec3<f32>, ray: vec3<f32>, alternate: bool) -> vec3<f32> {
    var spans: array<vec2<f32>, 16>;
    var start = 1e30;
    var end = 0.0;
    for (var i = 0u; i < plumes.count.x; i++) {
        let span = max(plume_span(i, origin, ray), vec2<f32>(0.0));
        spans[i] = span;
        if (span.x < span.y) {
            start = min(start, span.x);
            end = max(end, span.y);
        }
    }
    if (end > start && frame.hair_info.w != 0u) {
        end = world_intersect(frame.hair_info.w, origin, ray, end, true, false).w;
    }
    var thru = 1.0;
    var sum = vec3<f32>(0.0);
    for (var segment = 0u; segment < 32u && start < end && thru > 0.001; segment++) {
        var boundary = end;
        var rate = 0.0;
        var mask = 0u;
        for (var i = 0u; i < plumes.count.x; i++) {
            if (spans[i].y <= start || spans[i].x >= spans[i].y) { continue; }
            if (spans[i].x > start) {
                boundary = min(boundary, spans[i].x);
                continue;
            }
            boundary = min(boundary, spans[i].y);
            let d = abs(plume_turned(i, ray) / plumes.items[i].lattice.xyz);
            rate = max(rate, max(d.x, max(d.y, d.z)) * f32(plumes.count.z - 1u));
            mask |= 1u << i;
        }
        if (mask != 0u) {
            let steps = u32(clamp(ceil((boundary - start) * rate), 1.0, 24.0));
            let ds = (boundary - start) / f32(steps);
            for (var k = 0u; k < steps && thru > 0.001; k++) {
                let p = origin + ray * (start + (f32(k) + 0.5) * ds);
                var incident = vec4<f32>(0.0);
                for (var i = 0u; i < plumes.count.x; i++) {
                    if ((mask & (1u << i)) != 0u) { incident += plume_incident(i, p, alternate); }
                }
                let transmission = exp(-ds * incident.w);
                sum += incident.rgb * (thru * (1.0 - transmission) / max(1e-8, incident.w));
                thru *= transmission;
            }
        }
        start = boundary;
    }
    return sum;
}

fn plume_bounce(id: vec3<u32>, alternate: bool) {
    let i = id.y;
    let n = plumes.count.z;
    if (plumes.count.w == 0u || i >= plumes.count.x || id.x >= n * n * n) { return; }
    let cell = vec3<u32>(id.x % n, (id.x / n) % n, id.x / (n * n));
    let c = vec3<f32>(cell) / f32(n - 1u) * plumes.items[i].lattice.xyz;
    let origin = plume_place(i, c);
    let towards = select(origin - frame.camera_pos.xyz, -vec3<f32>(frame.view[0].z, frame.view[1].z, frame.view[2].z), frame.proj[3].w != 0.0);
    let view = towards / max(length(towards), 1e-6);
    let g = plumes.items[i].albedo.w;
    var bounce = vec3<f32>(0.0);
    var total = 0.0;
    var mean = vec3<f32>(0.0);
    // Antipodal Fibonacci directions in world space. Normalize the phase
    // weights so uniform illumination stays uniform at all anisotropies.
    for (var k = 0u; k < 32u; k++) {
        let angle = 2.39996323 * f32(k / 2u) + 0.3;
        let z = (f32(k / 2u) + 0.5) / 16.0;
        let ray = vec3<f32>(sqrt(1.0 - z*z) * vec2<f32>(cos(angle), sin(angle)), z) * select(1.0, -1.0, (k & 1u) != 0u);
        let phase = (1.0 - g*g) / pow(max(0.01, 1.0 + g*g - 2.0*g*dot(ray, view)), 1.5);
        let light = plume_gather(origin, ray, alternate);
        bounce += phase * light;
        total += phase;
        mean += light;
    }
    let to = plumes.items[i].place.z + 2u * id.x + 1u;
    plume_light[to] = plume_pack(plume_unpack(plume_light[to]) + bounce / total);
    if (plumes.scatter.x != 0u) {
        // Propagate only this order's angular mean. The accumulated view
        // radiance never feeds back into the next dispatch.
        let index = i * n * n * n + id.x;
        let at = plumes.count.w + 2u * index;
        let sigma = bitcast<f32>(plume_light[at]);
        let fraction = plumes.items[i].range.x * plume_at(i, c).value.x / max(sigma, 1e-8);
        let next = select(plumes.scatter.x + index, at + 1u, alternate);
        plume_light[next] = plume_pack(mean * plumes.items[i].albedo.rgb * (fraction / 32.0));
    }
}

@compute @workgroup_size(64)
fn cs_plume_scatter(@builtin(global_invocation_id) id: vec3<u32>) {
    plume_bounce(id, false);
}

@compute @workgroup_size(64)
fn cs_plume_alternate(@builtin(global_invocation_id) id: vec3<u32>) {
    plume_bounce(id, true);
}

// Bound the part of a light ray where transmission can change. At most
// six samples cover that interval instead of spending taps in clear air.
fn fire_axis(pixel:vec2<f32>)->vec3<f32>{
    let uv=pixel/32.0-1.0;
    var ray=vec3<f32>(uv,1.0-abs(uv.x)-abs(uv.y));
    if ray.z<0.0 {ray=vec3<f32>((1.0-abs(uv.yx))*select(vec2<f32>(-1.0),vec2<f32>(1.0),uv>=vec2<f32>(0.0)),ray.z);}
    return normalize(ray);
}

fn fire_interval(src:vec4<f32>,ray:vec3<f32>)->vec3<f32>{
    var lo=src.w;
    var hi=0.0;
    var bound=0.0;
    for(var i=0u;i<plumes.count.x;i++){
        let density=plumes.items[i].range.x+plumes.items[i].range.z;
        if density<=0.0 {continue;}
        let span=clamp(plume_span(i,src.xyz,ray),vec2<f32>(0.0),vec2<f32>(src.w));
        if span.x>=span.y {continue;}
        lo=min(lo,span.x);
        hi=max(hi,span.y);
        bound+=density*(span.y-span.x);
    }
    return vec3<f32>(lo,hi,bound);
}

// One 64-bit profile holds the two endpoints and six UNORM8 taps. Round
// endpoints outwards before sampling so even a sub-bin slab has width.
fn fire_profile(src:vec4<f32>,ray:vec3<f32>,span:vec3<f32>)->vec2<u32>{
    if span.z<0.0019 {return vec2<u32>(0xffffffffu);}
    let lo=floor(span.x*255.0/src.w)/255.0;
    let hi=ceil(span.y*255.0/src.w)/255.0;
    let step=(hi-lo)*src.w/6.0;
    var through=1.0;
    var a=vec4<f32>(lo,hi,0.0,0.0);
    var b=vec4<f32>(0.0);
    for(var k=0u;k<6u;k++){
        let start=src.xyz+ray*(lo*src.w+f32(k)*step);
        through*=exp(-plume_depth(start,ray,step,6.0,0.5));
        if k<2u {a[k+2u]=through;}else{b[k-2u]=through;}
    }
    return vec2<u32>(pack4x8unorm(a),pack4x8unorm(b));
}

// Refine 32² cells into four directions wherever the optical-depth bound
// admits a visible change. A work item owns both rows so no atomics or
// extra storage are needed at a moving edge.
@compute @workgroup_size(64)
fn cs_fire_visibility(@builtin(global_invocation_id) id:vec3<u32>) {
    let i=id.y/2u;
    let slot=(frame.fire_slots[i/4u][i%4u]>>(16u*(id.y%2u)))&65535u;
    if slot==0u || frame.hair_info.w==0u {return;}
    if !any(fire_lights[slot-1u].color_shadow.rgb>vec3<f32>(0.0)) {return;}
    let src=fire_lights[slot-1u].position_range;
    let origin=vec2<f32>(vec2<u32>(id.x%32u,id.x/32u))*2.0;
    let at=fire_table(frame.hair_info.w,id.y)+2u*id.x;
    var directions:array<vec3<f32>,4>;
    var spans:array<vec3<f32>,4>;
    var bound=0.0;
    for(var k=0u;k<4u;k++){
        let ray=fire_axis(origin+vec2<f32>(vec2<u32>(k%2u,k/2u))+0.5);
        directions[k]=ray;
        spans[k]=fire_interval(src,ray);
        bound=max(bound,spans[k].z);
    }
    if bound<0.025 {
        let axis=fire_axis(origin+1.0);
        let profile=fire_profile(src,axis,fire_interval(src,axis));
        ltc_table[at]=vec4<u32>(profile,profile);
        ltc_table[at+1u]=vec4<u32>(profile,profile);
        return;
    }
    for(var row=0u;row<2u;row++){
        let k=row*2u;
        let a=fire_profile(src,directions[k],spans[k]);
        let b=fire_profile(src,directions[k+1u],spans[k+1u]);
        ltc_table[at+row]=vec4<u32>(a,b);
    }
}
