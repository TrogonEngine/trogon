#include "reflection_direction.wgsl"
// Real-time ray tracing (god3.rt_trace, decision 0017): a compute shader
// traces each pixel's rays through a two-level BVH of the scene (a BVH per
// mesh in object space, and one over the frame's instances) and writes
// three resolve words per half-resolution cell, followed optionally by two
// reservoir banks in rt_out:
//
//	0: pack4x8unorm(ambient occlusion, sun visibility, encoded normal.xy)
//	1, 2: premultiplied reflected radiance and coverage, as
//	      pack2x16float pairs; 0 alpha means the sky (use the IBL)
//
// The resolve passes filter the noisy AO and shadow words over 5x5 pixels
// of similar depth, and (god3.rt_resolve_ao, god3.rt_resolve_refl) copy them
// into the AO map and the reflection texture the opaque pass reads.
// Positions and normals come from the depth prepass, like SSAO.
#include "frame.wgsl"
#include "ray_gaze.wgsl"
#include "rt_compute.wgsl"
#include "weather_noise.wgsl"
#include "fog_reflection.wgsl"
#include "irradiance.wgsl"
#include "cloud_shadow.wgsl"

const RT_STACK: u32 = 32u;
const BOX_MISS: f32 = 3.0e38;
const RT_FAR: f32 = 1e4;
const AO_REACH: f32 = 1.0;
const AO_RAYS: u32 = 2u;

struct Hit {
    t: f32,
    inst: u32,
    tri: u32,
    hit: bool,
    uv: vec2<f32>, // barycentrics of corners 1 and 2
};

// The distance at which o + t d enters the box, or BOX_MISS.
fn box_t(bmin: vec3<f32>, bmax: vec3<f32>, o: vec3<f32>, inv: vec3<f32>, tmax: f32) -> f32 {
    let a = (bmin - o) * inv;
    let b = (bmax - o) * inv;
    let lo = min(a, b);
    let hi = max(a, b);
    let t0 = max(max(lo.x, lo.y), max(lo.z, 0.0));
    let t1 = min(min(hi.x, hi.y), min(hi.z, tmax));
    return select(BOX_MISS, t0, t0 <= t1);
}

#include "ray_particles.wgsl"
#include "ray_splats.wgsl"

#ifdef NATIVE_RAYS
// All geometry is opaque triangles. The native scene keeps the same
// primitive order and instance records as the portable traversal.
fn raw_trace(o: vec3<f32>, d: vec3<f32>, tmax: f32, any: bool) -> Hit {
    if (tmax <= 0.00001) { return Hit(tmax, 0u, 0u, false, vec2<f32>(0.0)); }
    var query: ray_query;
    // Terminate on the first hit for shadow and visibility rays.
    let flags = select(0u, 4u, any);
    rayQueryInitialize(&query, ray_scene, RayDesc(flags, 255u, 0.00001, tmax, o, d));
    while (rayQueryProceed(&query)) {}
    let result = rayQueryGetCommittedIntersection(&query);
    if (result.kind != 1u) {
        return Hit(tmax, 0u, 0u, false, vec2<f32>(0.0));
    }
    let id = result.instance_custom_data;
    return Hit(result.t, id, rt_instances[id].offsets.y + result.primitive_index, true, result.barycentrics);
}
#else
// Möller-Trumbore, both faces: the distance (-1 for a miss) and the
// barycentrics of b and c.
fn tri_hit(o: vec3<f32>, d: vec3<f32>, a: vec3<f32>, b: vec3<f32>, c: vec3<f32>) -> vec3<f32> {
    let e1 = b - a;
    let e2 = c - a;
    let p = cross(d, e2);
    let det = dot(e1, p);
    // In object space det falls with the cube of the instance's scale. Only
    // zero is a parallel ray, the ranges below reject what is far off.
    if (det == 0.0) {
        return vec3<f32>(-1.0);
    }
    let inv = 1.0 / det;
    let s = o - a;
    let u = dot(s, p) * inv;
    // The two determinants of a shared edge round independently.
    // Admit a four-ulp overlap and keep the interpolated surface
    // attributes inside the triangle even on that overlap.
    let edge=0.00000047683716;
    if (u < -edge || u > 1.0+edge) {
        return vec3<f32>(-1.0);
    }
    let q = cross(s, e1);
    let v = dot(d, q) * inv;
    if (v < -edge || u + v > 1.0+edge) {
        return vec3<f32>(-1.0);
    }
    let x=clamp(u,0.0,1.0);
    return vec3<f32>(dot(e2, q) * inv, x, clamp(v,0.0,1.0-x));
}

fn tlas_or_blas(blas: bool, i: u32) -> BvhNode {
    if (blas) {
        return blas_nodes[i];
    }
    return tlas_nodes[i];
}

// The nearest hit along o + t d for t in (0, tmax), or with any, the first.
// One stack walks both levels: a leaf of the instances' BVH holds one
// instance, whose BVH is walked in its object space (t is the same there)
// until the stack drops back to where it was entered. Children are tested
// at their parent and the nearer is visited first.
fn raw_trace(o: vec3<f32>, d: vec3<f32>, tmax: f32, any: bool) -> Hit {
    var best = Hit(tmax, 0u, 0u, false, vec2<f32>(0.0));
    let inv_d = 1.0 / d;
    if (arrayLength(&tlas_nodes) == 0u || box_t(tlas_nodes[0].bmin, tlas_nodes[0].bmax, o, inv_d, tmax) == BOX_MISS) {
        return best;
    }
    var stack: array<u32, RT_STACK>;
    var sp = 0u;
    var cur = 0u;
    var blas = false;
    var exit_sp = 0u;
    var base = 0u; // the instance's first node
    var tri_base = 0u;
    var inst_i = 0u;
    var ro = o;
    var rd = d;
    var ri = inv_d;
    loop {
        var next = false;
        let nd = tlas_or_blas(blas, base + cur);
        if (nd.count == 0u) {
            let l = nd.left_or_first;
            let cl = tlas_or_blas(blas, base + l);
            let cr = tlas_or_blas(blas, base + l + 1u);
            let tl = box_t(cl.bmin, cl.bmax, ro, ri, best.t);
            let tr = box_t(cr.bmin, cr.bmax, ro, ri, best.t);
            if (tl != BOX_MISS && tr != BOX_MISS) {
                var far = l;
                cur = l + 1u;
                if (tl <= tr) {
                    cur = l;
                    far = l + 1u;
                }
                if (sp < RT_STACK) {
                    stack[sp] = far;
                    sp = sp + 1u;
                }
                next = true;
            } else if (tl != BOX_MISS) {
                cur = l;
                next = true;
            } else if (tr != BOX_MISS) {
                cur = l + 1u;
                next = true;
            }
        } else if (blas) {
            for (var j = 0u; j < nd.count; j = j + 1u) {
                let tri = (tri_base + nd.left_or_first + j) * 3u;
                let th = tri_hit(ro, rd, blas_tris[tri].xyz, blas_tris[tri + 1u].xyz, blas_tris[tri + 2u].xyz);
                if (th.x > 0.0 && th.x < best.t) {
                    best = Hit(th.x, inst_i, tri / 3u, true, th.yz);
                    if (any) {
                        return best;
                    }
                }
            }
        } else {
            // Into the instance's BVH, in its object space.
            inst_i = nd.left_or_first;
            let inst = rt_instances[inst_i];
            let lo = vec3<f32>(dot(inst.inv0, vec4<f32>(o, 1.0)), dot(inst.inv1, vec4<f32>(o, 1.0)), dot(inst.inv2, vec4<f32>(o, 1.0)));
            let ld = vec3<f32>(dot(inst.inv0.xyz, d), dot(inst.inv1.xyz, d), dot(inst.inv2.xyz, d));
            let li = 1.0 / ld;
            let root = blas_nodes[inst.offsets.x];
            if (box_t(root.bmin, root.bmax, lo, li, best.t) != BOX_MISS) {
                blas = true;
                exit_sp = sp;
                base = inst.offsets.x;
                tri_base = inst.offsets.y;
                ro = lo;
                rd = ld;
                ri = li;
                cur = 0u;
                next = true;
            }
        }
        if (!next) {
            if (blas && sp == exit_sp) {
                blas = false;
                base = 0u;
                ro = o;
                rd = d;
                ri = inv_d;
            }
            if (sp == 0u) {
                break;
            }
            sp = sp - 1u;
            cur = stack[sp];
        }
    }
    return best;
}

#endif

// Nearest geometric hits use the same primitive order in both backends.
// Resolve the material after traversal, advancing through rejected layers.
fn model_word(i:u32)->u32 {
    let w=textureDimensions(rt_neural).x;
    return pack4x8unorm(textureLoad(rt_neural,vec2<i32>(i32(i%w),i32(i/w)),0));
}
#include "neural_model.wgsl"

fn alpha_texel(start: u32, size: vec2<i32>, p: vec2<i32>) -> f32 {
    let q = (p + size) % size;
    if (start&0x80000000u)!=0u {
        let m=start&0x7fffffffu;
        // Intersections need only A. Dot the eight signed latents
        // against the high byte of each decoder row and round as TNTC.
        let xy=vec2<u32>(q);
        let address=neural_address(m,m+133u,(u32(size.x)+3u)/4u,xy,model_word(m+4u));
        let at=address.x;
        let row=address.y;
        if address.z==0u{return f32(model_word(at)>>24u)/255.0;}
        var sum=0;
        for(var k=0u;k<8u;k++){
            let z=bitcast<i32>(model_word(address.z+k/4u)<<(24u-8u*(k%4u)))>>24u;
            sum+=z*(bitcast<i32>(model_word(row+k*16u))>>24u);
        }
        let center=i32(model_word(at)>>24u);
        let scale=i32(model_word(at+1u)>>24u);
        return f32(clamp((center*16129+scale*4*sum+8064)/16129,0,255))/255.0;
    }
    let i = u32(q.y * size.x + q.x);
    let word = rt_coverage[start + i / 4u];
    return f32((word >> ((i & 3u) * 8u)) & 255u) / 255.0;
}

fn corner_uv(index: u32) -> vec2<f32> {
    return vec2<f32>(bitcast<f32>(rt_coverage[index]), bitcast<f32>(rt_coverage[index + 1u]));
}

#include "rt_surface.wgsl"

const PI: f32 = 3.14159265;
fn f_schlick(f0: vec3<f32>, vh: f32) -> vec3<f32> {
    return f0+(vec3<f32>(1.0)-f0)*pow(max(1.0-vh,0.0),5.0);
}
#include "thin_film.wgsl"

// Four independent spectral curves, followed by an optional n,k pair.
fn ray_spectral_mask(flags:u32)->u32 {
    return ((flags>>24u)&15u)|select(0u,48u,(flags&0x00040000u)!=0u);
}

fn ray_film(h: Hit)->vec4<f32> {
    let header = rt_instances[h.inst].offsets.w;
    if header==0u {return vec4<f32>(0.0);}
    let flags=rt_coverage[header+6u];
    if (flags & 0x00800000u)==0u {return vec4<f32>(0.0);}
    let at=header+select(12u,19u,(flags & 0x40000000u)!=0u)+16u*countOneBits(ray_spectral_mask(flags));
    var film = bitcast<vec4<f32>>(vec4<u32>(rt_coverage[at],rt_coverage[at+1u],rt_coverage[at+2u],0u));
    if ((flags & 0x00400000u) != 0u) {
        let tile = rt_coverage[at+3u];
        if (tile != 0u) {
            let st = fract(surface_uv(h,header,0x00200000u))*128.0-0.5;
            let p = vec2<u32>(vec2<i32>(floor(st))+vec2<i32>(128));
            var pair = vec2<f32>(0.0);
            for (var i=0u; i<4u; i++) {
                let d = vec2<u32>(i%2u,i/2u);
                let q = (p+d)%vec2<u32>(128u);
                let w = 1.0-abs(fract(st)-vec2<f32>(d));
                pair += w.x*w.y*unpack2x16float(rt_coverage[tile+q.y*128u+q.x]);
            }
            film.x = pair.x;
            film.z = pair.y;
        }
    }
    return film;
}

fn ray_f0(f0:vec3<f32>,cosine:f32,film:vec4<f32>,nm:f32)->vec3<f32> {
    if film.x<=0.0 || film.z<=0.0 {return f0;}
    return film_f0_at(clamp(cosine,0.0,1.0),f0,film,nm);
}

// x is opacity, y is negative for a forward-blended surface.
fn hit_coverage(h: Hit) -> vec2<f32> {
    let offsets = rt_instances[h.inst].offsets;
    let header = offsets.w;
    if (header == 0u) { return vec2<f32>(1.0, 0.0); }
    let cutoff = bitcast<f32>(rt_coverage[header]);
    let start = rt_coverage[header + 2u];
    var a = bitcast<f32>(offsets.z) * surface_color(h).a;
    if (start != 0u) {
        let uv = surface_uv(h, header, 1u);
        let size = vec2<i32>(i32(rt_coverage[header + 3u]), i32(rt_coverage[header + 4u]));
        var st = fract(uv) * vec2<f32>(size) - vec2<f32>(0.5);
        if (rt_coverage[header + 6u] & 0x80000000u) != 0u {
            st = clamp(uv * vec2<f32>(size) - vec2<f32>(0.5), vec2<f32>(0.0), vec2<f32>(size) - vec2<f32>(1.0));
        }
        let p = vec2<i32>(floor(st));
        let f = fract(st);
        // A single call site keeps model inference bounded on targets
        // which inline the whole ray traversal into each shader stage.
        var coverage=0.0;
        for(var i=0u;i<4u;i++){
            let d=vec2<i32>(i32(i%2u),i32(i/2u));
            let w=1.0-abs(f-vec2<f32>(d));
            coverage+=alpha_texel(start,size,p+d)*w.x*w.y;
        }
        a*=coverage;
    }
    if (cutoff < 0.0) { return vec2<f32>(clamp(a, 0.0, 1.0), cutoff); }
    return vec2<f32>(select(0.0, 1.0, a >= cutoff), cutoff);
}

fn past_hit(t: f32) -> f32 {
    return t + max(0.00002, t * 0.000002);
}

// Sun and moon have no record in rt_lights. Keep the sun ID used by
// photon pairs. A zero mask is the common unrestricted case.
fn shadow_mask(light: u32) -> u32 {
    if light==0xffffffffu {return frame.light_extra.y & 255u;}
    if light==0xfffffffeu {return frame.light_extra.z & 255u;}
    if light>=0xfffffffcu {return 0u;} // photons of the sky and of meshes
    return u32(fract(rt_lights[light].direction_type.w * 4.0) * 256.0);
}

// Whether rays test the light: it has a shadow map, or casts shadows without
// one (rayShadowSlot in lights.go).
fn light_shadows(k: u32) -> bool {
    let slot = rt_lights[k].color_shadow.w;
    return slot >= 0.0 || (slot > -2.0 && slot < -1.0);
}

// How far to look for what blocks the sun: nowhere when it casts no shadows.
fn sun_reach() -> f32 {
    return select(0.0, RT_FAR, (frame.light_extra.y & 256u) != 0u);
}

fn excluded_blocker(h: Hit, mask: u32) -> bool {
    if mask==0u {return false;}
    let excluded = u32(rt_instances[h.inst].albedo.w * 0.5);
    return ((excluded | mask) & 255u)==255u;
}

fn visibility(origin: vec3<f32>, dir: vec3<f32>, reach: f32, ao: bool, mask: u32) -> f32 {
    var distance = 0.0;
    var transmitted = 1.0;
#ifndef TROGON_SIMPLE_TRACE
#ifndef REFERENCE_DEEP
    if !ao && frame.ray_splats!=0u {transmitted=splat_transmittance(origin,dir,reach);}
#endif
#endif
    var result = 0.0;
    // Native any-hit traversal can stop at a more distant excluded
    // blocker. Use ordered hits whenever the light leaves objects out.
    let fast = !ao && (rt_coverage[0] & 1u) == 0u && mask == 0u;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        let h = raw_trace(origin + dir * distance, dir, reach - distance, fast);
        if (!h.hit) { break; }
        if excluded_blocker(h,mask) {
            distance = past_hit(distance+h.t);
            continue;
        }
        let opacity = hit_coverage(h).x;
        if (ao) { result += transmitted * opacity * (distance + h.t) / reach; }
        transmitted *= 1.0 - opacity;
        if (transmitted < 0.001) { break; }
        distance = past_hit(distance + h.t);
    }
    return result + transmitted;
}

#include "rt_lighting.wgsl"

// Forward-blended geometry did not write the opaque depth prepass.
fn primary_hit(origin: vec3<f32>, dir: vec3<f32>, reach: f32) -> Hit {
    var distance = 0.0;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        var h = raw_trace(origin + dir * distance, dir, reach - distance, false);
        if (!h.hit) { break; }
        h.t += distance;
        let mask = hit_coverage(h);
        if (mask.y >= 0.0 && mask.x > 0.0) { return h; }
        distance = past_hit(h.t);
    }
    return Hit(reach, 0u, 0u, false, vec2<f32>(0.0));
}

#include "ray_openings.wgsl"
#ifdef RAY_VOLUMES
#include "ray_volume_compute.wgsl"
#include "plume_sample.wgsl"
#include "plume_lit.wgsl"
#include "ray_medium.wgsl"
#endif

// A corner's normal, octahedron-encoded in its w.
fn corner_normal(w: f32) -> vec3<f32> {
    let e = unpack2x16snorm(bitcast<u32>(w));
    var n = vec3<f32>(e.x, e.y, 1.0 - abs(e.x) - abs(e.y));
    if (n.z < 0.0) {
        let s = select(vec2<f32>(-1.0), vec2<f32>(1.0), n.xy >= vec2<f32>(0.0));
        n = vec3<f32>((1.0 - abs(n.yx)) * s, n.z);
    }
    return n;
}

// The world normal at a hit: the corners' normals, interpolated.
fn hit_normal(h: Hit) -> vec3<f32> {
    let k = h.tri * 3u;
    var n = corner_normal(blas_tris[k].w) * (1.0 - h.uv.x - h.uv.y) + corner_normal(blas_tris[k + 1u].w) * h.uv.x +
        corner_normal(blas_tris[k + 2u].w) * h.uv.y;
    if (dot(n, n) < 1e-8) {
        let a = blas_tris[k].xyz;
        n = cross(blas_tris[k + 1u].xyz - a, blas_tris[k + 2u].xyz - a);
    }
    let inst = rt_instances[h.inst];
    // Normals transform by the inverse transpose: the inverse's rows.
    return normalize(inst.inv0.xyz * n.x + inst.inv1.xyz * n.y + inst.inv2.xyz * n.z);
}

fn view_pos(px: vec2<i32>) -> vec3<f32> {
    let size = vec2<i32>(frame.viewport.xy) - vec2<i32>(1);
    let q = clamp(px, vec2<i32>(0), size);
    let d = textureLoad(rt_depth, q, 0);
    let uv = (vec2<f32>(q) + 0.5) * frame.viewport.zw;
    let v = frame.inv_proj * vec4<f32>(uv.x * 2.0 - 1.0, 1.0 - uv.y * 2.0, max(d, 1e-7), 1.0);
    return v.xyz / v.w;
}

fn hash2(p: vec2<u32>, k: u32) -> vec2<f32> {
    var h = p.x * 1664525u + p.y * 1013904223u + k * 2654435769u;
    h = (h ^ (h >> 16u)) * 2246822519u;
    let a = h ^ (h >> 13u);
    let b = (a * 3266489917u) ^ (a >> 16u);
    return vec2<f32>(f32(a & 0xffffu), f32(b & 0xffffu)) / 65536.0;
}

// A direction in the cone of half-angle tan_half around axis.
fn cone_dir(axis: vec3<f32>, tan_half: f32, r: vec2<f32>) -> vec3<f32> {
    let t = normalize(select(cross(axis, vec3<f32>(0.0, 1.0, 0.0)), cross(axis, vec3<f32>(1.0, 0.0, 0.0)), abs(axis.y) > 0.9));
    let b = cross(axis, t);
    let rad = sqrt(r.x) * tan_half;
    let a = r.y * 6.2831853;
    return normalize(axis + (t * cos(a) + b * sin(a)) * rad);
}

// A cosine-weighted direction around n.
fn cosine_dir(n: vec3<f32>, r: vec2<f32>) -> vec3<f32> {
    let t = normalize(select(cross(n, vec3<f32>(0.0, 1.0, 0.0)), cross(n, vec3<f32>(1.0, 0.0, 0.0)), abs(n.y) > 0.9));
    let b = cross(n, t);
    let a = r.y * 6.2831853;
    return normalize((t * cos(a) + b * sin(a)) * sqrt(r.x) + n * sqrt(max(0.0001, 1.0 - r.x)));
}

// Sample k of count at a cell. The 4x4 cells around any point share out one
// evenly spread set, which the resolve averages in full: no noise remains.
// Temporal anti-aliasing also turns the set from frame to frame.
fn tile_sample(cell: vec2<u32>, k: u32, count: u32) -> vec2<f32> {
    let x = cell.x & 3u;
    let y = cell.y & 3u;
    let q = x ^ y;
    let order = ((q & 1u) << 3u) | ((y & 1u) << 2u) | (q & 2u) | (y >> 1u);
    let i = order + 16u * k;
    let turn = fract(8.0 * frame.temporal_jitter.x * min(frame.viewport.x, frame.output_size.x) * 0.618033989);
    return vec2<f32>((f32(i) + 0.5) / f32(16u * count), fract(f32(i) * 0.618033989 + turn));
}

#include "rt_hybrid.wgsl"

// Stretch the visible hemisphere to sample GGX microfacet normals. A
// disk projected along the stretched view avoids a grazing-angle bias.
fn visible_normal(v:vec3<f32>, n:vec3<f32>, alpha:f32, u:vec2<f32>)->vec3<f32> {
    let eye = -v;
    let nv = max(0.0,dot(n,eye));
    let stretched = normalize((eye-n*nv)*alpha+n*nv);
    let side = cross(n,stretched);
    var t = cross(n,select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(n.y)>0.9));
    if (dot(side,side)>0.000001) { t=side; }
    t=normalize(t);
    let angle = 6.2831853*u.y;
    let x = sqrt(u.x)*cos(angle);
    let y = mix(sqrt(max(0.0,1.0-x*x)),sqrt(u.x)*sin(angle),0.5+0.5*dot(stretched,n));
    let m = x*t+y*cross(stretched,t)+sqrt(max(0.0,1.0-x*x-y*y))*stretched;
    return normalize(m*alpha+n*((1.0-alpha)*max(0.0,dot(m,n))));
}

fn visible_gloss(v:vec3<f32>, n:vec3<f32>, alpha:f32, u:vec2<f32>)->vec3<f32> {
    return reflected_direction(v,visible_normal(v,n,alpha,u));
}

// Resolve the first covered triangle of the representative glossy sample
// separately. Its subject may never appear in the screen velocity buffer.
var<private> guide_subject:u32;
var<private> guide_position:vec3<f32>;
fn trace_gloss(eye:vec3<f32>,direction:vec3<f32>,cell:vec2<u32>,world:vec3<f32>,can_reuse:bool)->vec4<f32> {
    var refl = vec4<f32>(0.0);
    var ro=eye;
    var rd=direction;
    var hops=0u;
    var gain=vec3<f32>(1.0);
    var distance = 0.0;
    for (var layer = 0u; layer < 24u && distance < RT_FAR; layer++) {
        let hit = raw_trace(ro + rd * distance, rd, RT_FAR - distance, false);
        let opening=ray_opening(ro+rd*distance,rd,select(RT_FAR,hit.t,hit.hit),tile_sample(cell,hops,4u));
        let segment=select(select(RT_FAR-distance,hit.t,hit.hit),opening.distance,opening.distance>0.0 && hops<4u);
#ifdef TROGON_SIMPLE_TRACE
        let card=ParticleRayHit(0.0,vec4<f32>(0.0));
#else
        let card=reflected_card(ro+rd*distance,rd,segment);
#endif
        let reach=select(segment,card.distance,card.distance>0.0);
        if frame.reflected_air.w>0.0 {
            let mist=fog_on_ray(ro+rd*distance,rd,reach);
            refl+=(1.0-refl.a)*vec4<f32>(gain*mist.rgb,mist.a);
            if refl.a>=0.999 {break;}
        }
#ifdef RAY_VOLUMES
        let fog=ray_medium(ro+rd*distance,rd,reach,0.5);
        refl+=(1.0-refl.a)*vec4<f32>(gain*fog.rgb,1.0-fog.w);
        if refl.a>=0.999 {break;}
#endif
#ifndef TROGON_SIMPLE_TRACE
        if frame.ray_splats!=0u {
            let cloud=trace_splats(ro+rd*distance,rd,reach);
            refl+=(1.0-refl.a)*vec4<f32>(gain*cloud.rgb,cloud.a);
            if refl.a>=0.999 {break;}
        }
#endif
        if card.distance>0.0 {
            refl+=(1.0-refl.a)*vec4<f32>(gain*card.color.rgb,card.color.a);
            if refl.a>=0.999 {break;}
            distance=past_hit(distance+card.distance);
            continue;
        }
        if opening.distance>0.0 && hops<4u{
            refl+=vec4<f32>((1.0-refl.a)*gain*opening.backing,0.0);
            ro=opening.start;
            rd=opening.direction;
            gain*=opening.gain;
            hops++;
            distance=0.0;
            continue;
        }
        if (!hit.hit) {
            if hops>0u {refl+=(1.0-refl.a)*vec4<f32>(gain*reflected_ambient(ro,rd),1.0);}
            break;
        }
        let hp = ro + rd * (distance + hit.t);
        distance = past_hit(distance + hit.t);
        let opacity = hit_coverage(hit).x;
        if (opacity <= 0.0) { continue; }
        if frame.ray_guide!=0u && can_reuse && hops==0u && guide_subject==0u {
            guide_subject=hit.inst+1u;
            guide_position=hp;
        }
        // Share the shader between both legs. A second specular hit
        // cannot take its color from the view's screen history.
        var current=hit;
        var pos=hp;
        var incoming=rd;
        var tint=vec3<f32>(1.0);
        var color=vec3<f32>(0.0);
        for(var depth=0u;depth<2u;depth++){
            let surface=shade_ray(current,pos,incoming,cell,world,depth==0u && can_reuse && hops==0u && refl.a==0.0);
            color+=tint*surface.color;
            if depth>0u {break;}
            if !any(surface.mirror>vec3<f32>(0.02)){
                if frame.ray_history!=0u && hops==0u && opacity>=0.999 && !has_ray_glints(hit) {color=ray_screen_color(hp,color);}
                break;
            }
            let start=hp+surface.normal*0.002;
            let bounce=transport_primary(start,reflected_direction(rd,surface.normal),tile_sample(cell,layer,24u));
            color+=surface.mirror*bounce.leg.backing;
            current=bounce.surface;
            incoming=bounce.leg.direction;
            tint=surface.mirror*bounce.leg.gain;
            if !current.hit {
                color+=tint*reflected_ambient(hp,incoming);
                break;
            }
            pos=bounce.leg.start+incoming*current.t;
        }
        refl += (1.0 - refl.a) * opacity * vec4<f32>(color*gain, 1.0);
        if (refl.a >= 0.999) { break; }
    }
    return refl;
}

// The offline volume module only dispatches cs_reference. Omitting the
// unused real-time entry keeps its deep visibility code out of cs_trace.
#ifndef REFERENCE_DEEP
// Each invocation traces one cell of a half-resolution grid, for the
// top-left pixel of its 2x2 block; the resolve filters them back up.
@compute @workgroup_size(8, 8)
fn cs_trace(@builtin(global_invocation_id) id: vec3<u32>) {
    let w = u32(frame.viewport.x);
    let h = u32(frame.viewport.y);
    let cw = (w + 1u) / 2u;
    if (id.x >= cw || id.y >= (h + 1u) / 2u) {
        return;
    }
    let i = (id.y * cw + id.x) * 3u;
    let guide=frame.ray_guide+i*2u;
    if frame.ray_guide!=0u {rt_out[guide]=0u;}
    if (frame.reservoir_bank != 0u) {
        // A miss, a cutout or a change to a short light list retires history.
        rt_out[reservoir_address(id.xy,frame.reservoir_bank)] = 0u;
    }
    let px = vec2<i32>(id.xy * 2u);
    let depth = textureLoad(rt_depth, px, 0);
    if (depth <= 0.0) {
        rt_out[i] = pack4x8unorm(vec4<f32>(1.0));
        rt_out[i + 1u] = 0u;
        rt_out[i + 2u] = 0u;
        return;
    }
    // The view-space position and normal, as SSAO finds them.
    let p = view_pos(px);
    let r = view_pos(px + vec2<i32>(1, 0)) - p;
    let l = p - view_pos(px - vec2<i32>(1, 0));
    let dn = view_pos(px + vec2<i32>(0, 1)) - p;
    let up = p - view_pos(px - vec2<i32>(0, 1));
    var dx = r;
    if (dot(r, r) <= 0.0 || (dot(l, l) > 0.0 && abs(l.z) < abs(r.z))) {
        dx = l;
    }
    var dy = dn;
    if (dot(dn, dn) <= 0.0 || (dot(up, up) > 0.0 && abs(up.z) < abs(dn.z))) {
        dy = up;
    }
    var nv = normalize(cross(dy, dx));
    if (select(dot(nv, -p), nv.z, frame.proj[3].w != 0.0) < 0.0) {
        nv = -nv;
    }
    let world4 = frame.inv_view_proj * vec4<f32>((vec2<f32>(px) + 0.5) * frame.viewport.zw * vec2<f32>(2.0, -2.0) + vec2<f32>(-1.0, 1.0),
        depth, 1.0);
    let world = world4.xyz / world4.w;
    let n = normalize((vec4<f32>(nv, 0.0) * frame.view).xyz);
    let dist = select(length(p), -p.z, frame.proj[3].w != 0.0);
    let o = world + n * (0.002 * dist + 0.01);

    // The directional shadow and AO rays share the same traversal. Keep
    // one call site so shader backends can inline it even with volumes.
    let second=(frame.light_extra.z & 256u)!=0u;
    var sun=1.0;
    var moon=1.0;
    var ao=0.0;
    let peripheral=ray_periphery(vec2<f32>(px)+vec2<f32>(1.0));
    let ambient_count=select(AO_RAYS,1u,peripheral);
    for (var k=0u;k<2u+ambient_count;k++){
        let ambient=k>=2u;
        var dir:vec3<f32>;
        var mask=0u;
        if ambient {
            dir=cosine_dir(n,tile_sample(id.xy,k-2u,ambient_count));
        }else if k==0u{
            let to_sun=-frame.sun_dir.xyz;
            if sun_reach()<=0.0 || dot(n,to_sun)<=0.0 {continue;}
            dir=cone_dir(normalize(to_sun),frame.soft.x*0.5,tile_sample(id.xy,0u,1u));
            mask=frame.light_extra.y & 255u;
        }else{
            let toward=-frame.moon_dir.xyz;
            if !second || dot(n,toward)<=0.0 {continue;}
            dir=cone_dir(toward,frame.moon_color.w*0.5,tile_sample(id.xy+vec2<u32>(11u,5u),0u,1u));
            mask=frame.light_extra.z & 255u;
        }
        var open=visibility(o,dir,select(RT_FAR,AO_REACH,ambient),ambient,mask);
        if ambient {ao+=open*open;}
        else if k==0u {sun=open;}
        else {moon=open;}
    }
    if second {sun=(round(15.0*sun)+16.0*round(15.0*moon))/255.0;}
    rt_out[i] = pack4x8unorm(vec4<f32>(ao / f32(ambient_count), sun, nv.xy*0.5+0.5));

    // The mirror reflection, for glossy surfaces only: a ray from the eye
    // finds the surface (its roughness and smooth normal), and the
    // reflection uses direct light, indirect irradiance and emission.
    var refl = vec4<f32>(0.0);
    let eye = view_origin(world);
    let to_p = world - eye;
    let primary = primary_hit(eye, normalize(to_p), length(to_p) * 1.02 + 0.05);
    var rough = 1.0;
    let v = normalize(to_p);
    var sn = -v;
    if (primary.hit) {
        let maps=ray_maps(primary,6u);
        sn = mapped_hit_normal(primary,maps.normal_xy);
        if (dot(sn, v) > 0.0) {
            sn = -sn;
        }
        let paint = ray_paint(primary,eye+v*primary.t,hit_normal(primary),sn,-v,maps);
        rough = paint.rough;
        sn = paint.normal;
    }
    if (rough < 0.75) {
        let ro = eye + v * primary.t + sn * (0.002 * dist + 0.01);
        // Stratify the visible GGX lobe. Keep a single call site for
        // traversal because the direct DXIL compiler inlines all calls.
        let phase = u32(8.0+8.0*frame.temporal_jitter.x*min(frame.viewport.x,frame.output_size.x));
        let seed = hash2(id.xy,3u+phase);
        let full_count = select(select(2u,4u,rough>=0.25),1u,rough<=0.05);
        let count = select(full_count,max(1u,full_count/2u),peripheral);
        let alpha = rough*rough;
        var total = 0.0;
        for (var k=0u; k<count; k++) {
            var rd = reflected_direction(v,sn);
            var weight = 1.0;
            if (full_count>1u) {
                let u = vec2<f32>((f32(k)+seed.x)/f32(count),fract(seed.y+f32(k)*0.618033989));
                rd = visible_gloss(v,sn,alpha,u);
                let cosine = dot(sn,rd);
                if (cosine<=0.0) { continue; }
                // Smith G1 on the outgoing leg. The split-sum BRDF in the
                // surface pass supplies Fresnel and total specular energy.
                weight = 2.0*cosine/(cosine+sqrt(alpha*alpha+(1.0-alpha*alpha)*cosine*cosine));
            }
            refl += trace_gloss(ro,rd,id.xy,world,total==0.0)*weight;
            total += weight;
        }
        // Uncovered samples retain their share of the prefiltered sky.
        refl /= max(0.00001,total);
        if frame.ray_guide!=0u && guide_subject!=0u {
            rt_out[guide]=guide_subject;
            rt_out[guide+1u]=bitcast<u32>(guide_position.x);
            rt_out[guide+2u]=bitcast<u32>(guide_position.y);
            rt_out[guide+3u]=bitcast<u32>(guide_position.z);
            rt_out[guide+4u]=pack4x8snorm(vec4<f32>(sn,0.0));
            rt_out[guide+5u]=primary.inst;
        }
    }
    if (frame.ray_history!=0u && rough>0.05 && refl.a>0.0) {
        refl = ray_filter(world,refl,rough);
    }
    rt_out[i + 1u] = pack2x16float(refl.rg);
    rt_out[i + 2u] = pack2x16float(refl.ba);
}
#endif
