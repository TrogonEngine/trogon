// Lights the volumes by a coarse grid over each: how much sun and sky get
// there through all of them, and the light of lamps and glowing volumes.
// The local shadow addresses and resident pages belong to the view.
#include "plume_shadows_compute.wgsl"
#include "local_shadow_face.wgsl"
#include "volume_shadow.wgsl"
#include "plume_compute.wgsl"
#include "plume_sample.wgsl"
#include "world_trace.wgsl"

const PLUME_BLOCKS: u32 = 4u; // emitters along a side of a volume

// A single isotropic source per volume, placed at the luminance centroid.
// The grid is already in world units. Cluster coverage is padded on the CPU
// so even a moving flame stays inside the allocated cells.
@compute @workgroup_size(16)
fn cs_plume_fire(@builtin(local_invocation_index) i:u32) {
    if i>=plumes.count.x {return;}
    let slot=frame.fire_slots[i/4u][i%4u];
    if slot==0u {return;}
    let j=slot-1u;
    var power=vec3<f32>(0.0);
    var center=vec3<f32>(0.0);
    let lum=vec3<f32>(0.2126,0.7152,0.0722);
    for(var k=0u;k<64u;k++){
        let p=plumes.items[i].place.w + k*4u;
        let energy=vec3<f32>(bitcast<f32>(plume_light[p]),bitcast<f32>(plume_light[p+1u]),bitcast<f32>(plume_light[p+2u]));
        let cell=vec3<f32>(vec3<u32>(k%4u,(k/4u)%4u,k/16u))+0.5;
        center+=cell*dot(energy,lum);
        power+=energy;
    }
    let point=plume_place(i,center*plumes.items[i].lattice.xyz/(4.0*max(dot(power,lum),1e-8)));
    let range=fire_lights[j].position_range.w;
    fire_lights[j].position_range=vec4<f32>(point,range);
    // Keep the volume identity even when no geometry table is available.
    // Water reflects this source directly instead of drawing a second glint.
    fire_lights[j].color_shadow=vec4<f32>(power/12.56637,-2.0-f32(i));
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

@compute @workgroup_size(64)
fn cs_plume_light(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.y;
    let n = plumes.count.z;
    if (i >= plumes.count.x || id.x >= n * n * n) { return; }
    let cell = vec3<u32>(id.x % n, (id.x / n) % n, id.x / (n * n));
    let c = vec3<f32>(cell) / f32(n - 1u) * plumes.items[i].lattice.xyz;
    let p = plume_place(i, c);
    // Neighbours start their steps at different depths, which the filter of
    // the grid averages.
    let jitter = 0.25 + 0.5 * f32((cell.x + cell.y + cell.z) & 1u);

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
    // Light from fire spreads through smoke by scattering again and again,
    // so it dims by less than its straight path would.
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
            glow += power / (12.566 * d2) * exp(-0.35 * plume_depth(p, delta / d, d, 3.0, 0.5));
        }
    }
    let to = plumes.items[i].place.z + 2u * id.x;
    plume_light[to] = u32(sun * 65535.0 + 0.5) | (u32(min(sky, 1.0) * 65535.0 + 0.5) << 16u);
    plume_light[to + 1u] = plume_pack(glow);
}

// Eight radial intervals along each octahedral direction. Store the
// transmittance, including live smoke outside the emitting volume.
@compute @workgroup_size(64)
fn cs_fire_visibility(@builtin(global_invocation_id) id:vec3<u32>) {
    let i=id.y;
    let slot=frame.fire_slots[i/4u][i%4u];
    if slot==0u || frame.hair_info.w==0u {return;}
    let src=fire_lights[slot-1u].position_range;
    let uv=(vec2<f32>(vec2<u32>(id.x%32u,id.x/32u))+0.5)/16.0-1.0;
    var ray=vec3<f32>(uv,1.0-abs(uv.x)-abs(uv.y));
    if ray.z<0.0 {ray=vec3<f32>((1.0-abs(uv.yx))*select(vec2<f32>(-1.0),vec2<f32>(1.0),uv>=vec2<f32>(0.0)),ray.z);}
    ray=normalize(ray);
    let at=fire_table(frame.hair_info.w,i)+2u*id.x;
    let step=src.w/8.0;
    var through=1.0;
    for(var k=0u;k<2u;k++){
        var taps=vec4<f32>(0.0);
        for(var j=0u;j<4u;j++){
            let start=src.xyz+ray*(f32(4u*k+j)*step);
            through*=exp(-plume_depth(start,ray,step,6.0,0.5));
            taps[j]=through;
        }
        ltc_table[at+k]=bitcast<vec4<u32>>(taps);
    }
}
