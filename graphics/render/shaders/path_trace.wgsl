// Traced lighting, first stage: for each pixel, light that reaches its
// surface directly, and one path of indirect light (or, in front of glass,
// one path from the eye). path_filter.wgsl accumulates and smooths the
// result, path_resolve.wgsl adds it to the picture. rt_out is the memory of
// path_data.wgsl here, rt_previous_hdr the surface buffer, rt_lights all
// lights of the packet, and rt_irradiance the filtered environment: a path
// that leaves the scene needs radiance.
#include "rt.wgsl"
#include "spectral.wgsl"
#include "reference_glass.wgsl"
#include "surface_buffer.wgsl"
#include "path_data.wgsl"
#include "path_bsdf.wgsl"
#include "path_emitters.wgsl"
#include "path_motion.wgsl"
#include "portal_light.wgsl"
#include "path_reservoir.wgsl"
#include "path_indirect.wgsl"
#include "path_guiding.wgsl"
#include "caustic_hash.wgsl"

// Glass faces a path may cross besides its bounces.
const PATH_FACES: u32 = 8u;

// The moon's name where lamps have an index (shadow_mask).
const PATH_MOON: u32 = 0xfffffffeu;

fn path_word(i: u32) -> u32 { return rt_out[i]; }
fn path_moved(px: vec2<i32>) -> vec4<f32> {
    if (textureDimensions(rt_velocity).x <= 1u) { return vec4<f32>(0.0); }
    return textureLoad(rt_velocity, path_global(px), 0);
}

fn path_ltc(i: u32) -> u32 { return rt_out[PATH_LTC + i]; }

// Read the current frame's world-space photons at a secondary surface.
// A count-weighted sample from each lane bounds the work at a focus.
fn path_caustic(p:vec3<f32>,n:vec3<f32>)->vec3<f32>{
    let start=path_word(39u);
    if start==0u {return vec3<f32>(0.0);}
    let scale=path_float(45u);
    let lo=bitcast<vec3<u32>>(vec3<i32>(floor(p*scale-0.5)));
    var sum=vec3<f32>(0.0);
    for(var k=0u;k<8u;k++){
        let cell=lo+(vec3<u32>(k,k>>1u,k>>2u)&vec3<u32>(1u));
        let first=beam_bucket(cell,path_word(44u));
        for(var lane=0u;lane<8u;lane++){
            let at=start+(first+lane)*9u;
            let count=path_word(at);
            if count==0u {continue;}
            let delta=(path_vec3(at+2u)-p)*(2.0*scale);
            let d2=dot(delta,delta);
            if d2>=1.0 || abs(dot(n,delta))>0.15 {continue;}
            let normal=normalize(corner_normal(path_float(at+8u)));
            if dot(n,normal)>0.85 {
                sum+=path_vec3(at+5u)*(f32(count)*(1.0-d2));
            }
        }
    }
    return sum*(0.96*path_float(46u)*8.0*scale*scale/3.14159265);
}

// A sequence that fills the unit cube evenly over frames, shifted for each
// pixel and use (Roberts 2018, The Unreasonable Effectiveness of
// Quasirandom Sequences). Values that decide together must come from one
// call: two calls advance in step.
fn path_even(px: vec2<u32>, k: u32) -> vec3<f32> {
    return path_even_at(px, k, path_turn());
}

fn path_even_at(px: vec2<u32>, k: u32, turn: u32) -> vec3<f32> {
    let use_id = k + (turn >> 10u) * 7919u;
    let shift = vec3<f32>(hash2(px, use_id), hash2(px, use_id + 1u).x);
    return fract(shift + f32(turn & 1023u) * vec3<f32>(0.819172513, 0.671043607, 0.549700478));
}

fn path_sky(d: vec3<f32>) -> vec3<f32> {
    return textureSampleLevel(rt_irradiance, rt_sampler, d, 0, 0.0).rgb * frame.env.x;
}

// Whether a light's way from p crosses glass that focuses it. Its caustics
// then bring what a tinted straight shadow would.
fn path_focused(p: vec3<f32>, d: vec3<f32>, reach: f32, mask: u32) -> bool {
    if (path_word(36u) == 0u) { return false; }
    var distance = 0.0;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        let h = raw_trace(p + d * distance, d, reach - distance, false);
        if (!h.hit) { return false; }
        for (var i = 0u; i < (path_word(36u) & 65535u); i++) {
            if (path_word(72u + i) == h.inst && !excluded_blocker(h,mask)) { return true; }
        }
        distance = past_hit(distance + h.t);
    }
    return false;
}

fn path_focuses(k: u32) -> bool {
    if (!path_flag(PATH_CAUSTICS)) { return false; }
    for (var i = 0u; i < path_word(38u); i++) {
        if (path_word(40u + i) == k) { return true; }
    }
    return false;
}

// Other sources with photons: bit 0 of word 37 is the sun, bit 1 glowing
// meshes and bit 2 the sky.
fn path_photons(bit: u32) -> bool { return (path_word(37u) & bit) != 0u; }

fn path_caster(inst: u32) -> bool {
    for (var i = 0u; i < path_word(37u) >> 8u; i++) {
        if (path_word(72u + i) == inst) { return true; }
    }
    return false;
}

fn path_moon_reach() -> f32 { return select(0.0, RT_FAR, (frame.light_extra.z & 256u) != 0u); }

// Keep one copy of the glass and caustic traversals when DXIL inlines
// the sun, moon and local reservoir sample. The moon has no caustics.
fn path_primary_visibility(p: vec3<f32>, u: vec2<f32>, k: u32) -> vec3<f32> {
    var open = 1.0;
    var reach = RT_FAR;
    var l: vec3<f32>;
    var photons = false;
    var shadows = true;
    if (k == PATH_MOON) {
        open = moon_cloud_visibility(p);
        shadows = path_moon_reach() > 0.0;
        l = cone_dir(-frame.moon_dir.xyz, frame.moon_color.w * 0.5, u);
    } else if (k == 0xffffffffu) {
        open = cloud_visibility(p);
        shadows = sun_reach() > 0.0;
        l = cone_dir(path_sunward(), frame.soft.x * 0.5, u);
        photons = path_photons(1u);
    } else {
        // The reservoir already checked opaque blockers.
        shadows = (rt_coverage[0] & 1u) != 0u && light_shadows(k);
        let beam = path_light_point(k, p, u) - p;
        let extent = length(beam);
        if (extent <= 0.002) { return vec3<f32>(1.0); }
        l = beam / extent;
        reach = extent - 0.001;
        photons = path_focuses(k);
    }
    // Light through an opening comes from cs_direct's list of routes.
    if (opening_between(p, l, reach)) { return vec3<f32>(0.0); }
    if (!shadows) { return vec3<f32>(open); }
    if (photons && path_focused(p, l, reach, shadow_mask(k))) { return vec3<f32>(0.0); }
    return open * ref_visibility(p, l, reach, 0.0, vec3<f32>(0.0), k);
}

// What the sun or the moon brings a surface: nothing outside its channels.
fn path_day(s: PathLobes, moon: bool) -> PathReflected {
    if (!hit_shares(select(frame.light_extra.y, frame.light_extra.z, moon))) {
        return PathReflected(vec3<f32>(0.0), vec3<f32>(0.0));
    }
    return path_reflect(s, select(path_sunward(), -frame.moon_dir.xyz, moon), select(frame.sun_color.rgb, frame.moon_color.rgb, moon));
}

// Direct light at a hit away from the eye, both lobes: the sun or one local
// light, whichever chance picks by what they would bring. One shadow ray a
// surface keeps the cost of a bounce down. What a mapped surface reflects
// of a light with photons arrives as caustics.
fn path_direct(s: PathLobes, p: vec3<f32>, px: vec2<u32>, seed: u32, nm: f32, basis: vec3<f32>, sharp:bool, mapped:bool) -> vec3<f32> {
    var day = path_day(s, false);
    let night = path_day(s, true);
    if (mapped && path_photons(1u)) { day.specular = vec3<f32>(0.0); }
    var c = s.diffuse * day.diffuse + day.specular;
    let u = path_random(px, seed + 3u);
    var dir = cone_dir(path_sunward(), frame.soft.x * 0.5, u);
    var reach = sun_reach();
    var emitter = 0xffffffffu;
    let moonlit = s.diffuse * night.diffuse + night.specular;
    let moon = path_luma(moonlit);
    if (moon > 0.0) {
        let chance = moon / (moon + path_luma(c));
        if (path_random(px, seed + 6u).x < chance) {
            c = moonlit / chance;
            dir = cone_dir(-frame.moon_dir.xyz, frame.moon_color.w * 0.5, u);
            reach = path_moon_reach();
            emitter = PATH_MOON;
        } else {
            c /= 1.0 - chance;
        }
    }
    let pick = path_candidates(s, p, px, seed, 4u);
    let sun = path_luma(c);
    if (pick.weight > 0.0) {
        var l = path_shade_lamp(pick.light, p, s, sharp);
        if (mapped && path_focuses(pick.light)) { l.specular = vec3<f32>(0.0); }
        let lamp = (s.diffuse * l.diffuse + l.specular) * pick.weight;
        let worth = path_luma(lamp);
        let chance = worth / max(worth + sun, 1e-12);
        if (path_random(px, seed + 5u).x < chance) {
            emitter = pick.light;
            c = lamp / chance;
            reach = 0.0;
            if (light_shadows(pick.light)) {
                let beam = path_light_point(pick.light, p, pick.point) - p;
                let extent = length(beam);
                if (extent > 0.002) {
                    dir = beam / extent;
                    reach = extent - 0.001;
                }
            }
        } else {
            c /= 1.0 - chance;
        }
    }
    if (all(c <= vec3<f32>(0.0))) { return c; }
    if path_word(39u)!=0u && reach>0.0 {
        let focused=select(path_focuses(emitter),path_photons(1u),emitter==0xffffffffu);
        if focused && path_focused(p,dir,reach,shadow_mask(emitter)) {return vec3<f32>(0.0);}
    }
    c = ref_spectrum(c, basis);
    if (emitter == 0xffffffffu) { c *= cloud_visibility(p); }
    if (emitter == PATH_MOON) { c *= moon_cloud_visibility(p); }
    if (reach > 0.0) { c *= ref_visibility(p, dir, reach, nm, basis, emitter); }
    return c;
}

struct PathResult {
    light: vec3<f32>,
    distance: f32, // to the first hit
    normal: vec3<f32>,
    pane: u32,
    receiver: u32,
    point: vec3<f32>,
    travel: f32,
};

// Transform a rigid hit back through its local position. W holds the
// previous TLAS slot plus one, zero when no matching pose exists.
fn path_old_hit(slot:u32,p:vec3<f32>)->vec4<f32>{
    if slot==0u || slot>path_word(47u) {return vec4<f32>(0.0);}
    let at=PATH_LIGHTS+4u*path_word(11u)+13u*(slot-1u);
    let m=rt_instances[slot-1u];
    let w=vec4<f32>(p,1.0);
    let local=vec4<f32>(dot(m.inv0,w),dot(m.inv1,w),dot(m.inv2,w),1.0);
    let previous=vec3<f32>(dot(path_row(at),local),dot(path_row(at+4u),local),dot(path_row(at+8u),local));
    return vec4<f32>(previous-p,f32(path_word(at+12u)&65535u));
}

// Both glass lobes have a separate virtual image. A reflecting plane
// mirrors the endpoint motion relative to the plane, while transmission
// carries it onward. For curved and rough glass this is a local estimate.
fn path_glass_guide(px:vec2<i32>,j:u32,eye:vec3<f32>,ray:vec3<f32>,r:PathResult){
    let at=path_at(path_history(false),6u,px);
    let key=path_at(path_reservoirs(false),2u,px);
    rt_out[key+j]=r.pane|(r.receiver<<16u);
    // Word zero must remain the immutable priority for opaque neighbours.
    rt_out[at+1u+j]=0u;
    if j==0u {rt_out[at+3u]=0u;}
    rt_out[at+4u+j]=0u;
    if !path_has_history() || r.travel<=0.0 {return;}
    let plane=path_old_hit(r.pane,eye+ray*r.distance);
    var hit=path_old_hit(r.receiver,r.point);
    if r.receiver==65535u {hit=vec4<f32>(0.0,0.0,0.0,65535.0);}
    if plane.w<=0.0 || hit.w<=0.0 {return;}
    var delta=hit.xyz;
    if j==1u {delta-=2.0*r.normal*dot(r.normal,delta-plane.xyz);}
    let image=eye+ray*r.travel+delta;
    let prev=path_reproject(image);
    if prev.z<=0.0 {return;}
    let distance=select(length(image-path_vec3(60u)),prev.z,path_flag(PATH_ORTHO));
    rt_out[at+1u+j]=pack2x16unorm(prev.xy/vec2<f32>(path_old_size()));
    let bits=pack2x16float(vec2<f32>(min(distance,60000.0),0.0));
    rt_out[at+3u]=path_word(at+3u)|(bits<<(16u*j));
    rt_out[at+4u+j]=u32(plane.w)|(u32(hit.w)<<16u);
}

// The light that arrives at o from direction d. One loop follows glass and
// opaque surfaces alike, so each kind of ray has a single call site.
// gathers says that the path starts as the diffuse light of a surface
// which has its photons already.
fn path_arriving(start: vec3<f32>, first: vec3<f32>, px: vec2<u32>, bounces: u32, lane: u32, visible:bool, gathers:bool, secondary:bool) -> PathResult {
    var out = PathResult(vec3<f32>(0.0), RT_FAR, -first,0u,0u,vec3<f32>(0.0),0.0);
    var travel=0.0;
    var see_lamps=visible;
    var o = start;
    var d = first;
    var beta = vec3<f32>(1.0);
    var basis = vec3<f32>(0.0);
    var nm = 0.0;
    var media: array<u32, 6>;
    var depth = 0u;
    var left = bounces;
    var gathered = gathers;
    // Whether the last surface since then sent photons on.
    var caster = false;
    for (var step = 0u; step < bounces + PATH_FACES; step++) {
        let seed = 64u + 256u * step;
        let medium = media[depth];
        trace_blends=secondary || step>0u;
        let flight=ref_transport(o,d,px,path_turn()*1009u+seed,medium);
        let h=flight.surface;
        o=flight.leg.start;
        d=flight.leg.direction;
        out.light+=beta*ref_spectrum(flight.leg.backing,basis);
        if flight.leg.distance>0.0 {beta*=ref_spectrum(flight.leg.gain,basis);}
        var stop_at=select(RT_FAR,h.t,h.hit);
        var lamp:LampHit;
        if see_lamps {
            lamp=path_lamp_hit(o,d,stop_at,path_word(11u));
            if lamp.index!=0xffffffffu {stop_at=lamp.t;}
        }
        let card_stride=path_word(8u)>>16u;
        if trace_blends && medium==0u && (card_stride!=0u || frame.ray_splats!=0u) {
            let root=select(0u,PATH_PIXELS+path_word(7u)*card_stride,card_stride!=0u);
            let fx=ray_effects(o,d,stop_at,root);
            out.light+=beta*ref_spectrum(fx.rgb,basis);
            beta*=1.0-fx.a;
            if fx.a>=0.99999 {break;}
        }
        if see_lamps {
            if lamp.index!=0xffffffffu {
                if medium!=0u {beta*=ref_absorption(medium,lamp.t,basis,nm);}
                if step==0u {
                    out.distance=flight.leg.distance+lamp.t;
                    out.normal=lamp.n;
                }
                if !(caster && path_focuses(lamp.index)) {
                    out.light+=beta*ref_spectrum(path_lamp_color(lamp,o,d),basis);
                }
                break;
            }
        }
        if (!h.hit) {
            if step==0u && lane==2u {break;}
            if lane!=0u && out.receiver==0u && step>0u {
                out.receiver=65535u;
                out.travel=60000.0;
            }
            if (!(caster && path_photons(4u))) { out.light += beta * ref_spectrum(path_sky(d), basis); }
            break;
        }
        let pos = o + d * h.t;
        var n = hit_normal(h);
        let front = dot(n, d) < 0.0;
        if (!front) { n = -n; }
        if (step == 0u) {
            out.distance = flight.leg.distance+h.t;
            out.normal = n;
            out.pane=h.inst+1u;
        }
        let m = rt_instances[h.inst];
        let maps=ray_maps(h,19u);
        let mr = maps.mr;
        // The mesh's side, which offsets and photons keep.
        let side = n;
        let paint = ray_paint(h,pos,n,n,-d,maps);
        n = paint.normal;
        let albedo = clamp(paint.base, vec3<f32>(0.0), vec3<f32>(1.0));
        let g = ref_glass(h);
        if lane!=0u && out.receiver==0u {
            travel+=flight.leg.distance+h.t;
            if g==0u {
                out.travel=travel;
                out.receiver=h.inst+1u;
                out.point=pos;
            }
        }
        let second=step==0u && lane==2u;
        if second && g==0u {break;}
        if (medium != 0u) { beta *= ref_absorption(medium, h.t,basis,nm); }
        if !second && !(caster && path_photons(2u)) {
            out.light += beta * ref_spectrum(paint.glow, basis) * ref_curve(m.offsets.w,1u,nm,1.0);
        }
        if (gathered) {
            // Panes let photons on to the caster behind them. Metal
            // without photons does not.
            if (path_caster(h.inst)) { caster = true; } else if (g == 0u) { caster = false; }
        }
        if (g != 0u) {
            let thickness = ref_value(g + 2u);
            let sheet = thickness >= 0.0;
            let entering = front || sheet;
            var event = path_random(px, seed + 11u);
            if (step == 0u) { event = path_even(px, 1201u).xy; }
            if (!entering || event.x < ref_transmission(g, mr)) {
                if (path_flag(PATH_DISPERSION) && nm == 0.0 && !sheet && (ref_value(g + 1u) > 0.0 || (rt_coverage[g-6u] & 0x0f000000u) != 0u)) {
                    // From here on the path carries one wavelength. The
                    // bands' responses add up to white over 16 frames.
                    let band = (path_turn() * 7u + u32(hash2(px, 977u).x * 16.0)) % 16u;
                    let at = 400.0 + 20.0 * f32(band);
                    nm = mix(max(400.0, at - 10.0), min(700.0, at + 10.0), path_random(px, seed + 19u).x);
                    basis = spectral_basis(band);
                    beta = dot(beta, basis) * spectral_response(band);
                }
                var incident = ref_ior(medium, nm);
                var target_ior = ref_ior(g, nm);
                if (!entering) {
                    // The path may have started inside a closed volume.
                    if (depth == 0u) { incident = target_ior; beta *= ref_absorption(g, h.t,basis,nm); }
                    target_ior = ref_ior(media[max(1u, depth) - 1u], nm);
                }
                let eta = incident / target_ior;
                let facet = ref_facet(n, d, eta, sheet, paint.rough, path_random(px, seed + 113u));
                var f = facet.fresnel;
                var reflected_rgb=vec3<f32>(f.x);
                if entering && (rt_coverage[m.offsets.w+6u]&0x00800000u)!=0u {
                    reflected_rgb=coated_glass(h,eta,-dot(d,facet.normal),f.x,nm,sheet && facet.alpha==0.0);
                    f.x=dot(reflected_rgb,vec3<f32>(0.33333333));
                }
                let bias = max(0.00003, 0.000002 * h.t);
                var reflect_ray=event.y<f.x;
                if step==0u && lane!=0u {
                    // Deterministic Fresnel splitting pays each lobe's
                    // energy once, without inverse probability weighting.
                    reflect_ray=second;
                    beta*=select(vec3<f32>(1.0)-reflected_rgb,reflected_rgb,second);
                    if all(abs(beta)<vec3<f32>(1e-8)) {break;}
                }else if reflect_ray {
                    beta*=reflected_rgb/max(1e-10,f.x);
                }else{
                    beta*=(vec3<f32>(1.0)-reflected_rgb)/max(1e-10,1.0-f.x);
                }
                let exit=ref_walk(facet,d,n,eta,sheet,reflect_ray,px,seed+path_turn()*379u);
                d=exit.dir;
                o=pos+select(n,-n,exit.through)*bias;
                if exit.through && entering {beta*=ref_spectrum(albedo,basis)*ref_curve(m.offsets.w,0u,nm,1.0);}
                if sheet {
                    beta*=ref_absorption(g,exit.distance*thickness,basis,nm);
                    o+=exit.offset*thickness;
                    travel+=exit.distance*thickness;
                }else if exit.through {
                    beta*=eta*eta;
                    if entering && depth<5u {depth++;media[depth]=g;}
                    else if !entering && depth>0u {depth--;}
                }
                continue;
            }
        }
        if second {break;}
        let metal = paint.metal;
        let tint = albedo * ref_curve(m.offsets.w,0u,nm,1.0);
        let conductor=conductor_power(m.offsets.w,nm,1.0,1.0);
        let optical=select(tint,vec3<f32>(conductor),conductor>=0.0);
        let film = ray_film(h);
        let f0 = ray_f0(mix(vec3<f32>(0.04),optical,metal),-dot(n,d),film,nm);
        let s = path_lobes(n, -d, tint * (1.0 - metal), f0, clamp(paint.rough, 0.045, 1.0));
        o = pos + side * max(0.0003, 0.00002 * h.t);
        let carries = g == 0u && ref_polished(metal, s.rough);
        if (!carries) { gathered = false; caster = false; }
        let sharp=path_flag(PATH_LAMPS) && left>1u && s.rough<0.25;
        out.light += beta * path_direct(s, o, px, seed + 23u, nm, basis,sharp,caster);
        if metal<1.0 && path_word(39u)!=0u {
            var landed=s.diffuse*path_caustic(pos,side);
            // The diffuse lobe gets what a film lets through.
            if film.x>0.0 && film.z>0.0 {landed*=(vec3<f32>(1.0)-f0)/0.96;}
            out.light+=beta*ref_spectrum(landed,basis);
        }
        if (left <= 1u) { break; }
        left--;
        let next = path_bounce(s, path_random(px, seed + 41u).x, path_random(px, seed + 43u));
        see_lamps=sharp && next.gloss;
        if (!next.gloss) { gathered = path_word(39u) != 0u && g == 0u && !carries; caster = false; }
        beta *= ref_spectrum(next.weight, basis);
        d = next.dir;
        let most = max(abs(beta.r), max(abs(beta.g), abs(beta.b)));
        if (most < 0.0005) { break; }
        // End paths that carry little by chance, once two bounces deep.
        if (left + 1u < bounces) {
            let keep = clamp(most, 0.05, 1.0);
            if (path_random(px, seed + 47u).x >= keep) { break; }
            beta /= keep;
        }
    }
    return out;
}

// Bounds rare bright samples relative to what the picture can show.
fn path_bound(c: vec3<f32>) -> vec3<f32> {
    let limit = 64.0 / max(frame.env.y, 0.0001);
    let peak = max(abs(c.r), max(abs(c.g), abs(c.b)));
    return select(c, c * (limit / peak), peak > limit);
}

fn path_store(i: u32, l: PathLight) {
    let w = path_encode(l);
    rt_out[i] = w.x;
    rt_out[i + 1u] = w.y;
    rt_out[i + 2u] = w.z;
    rt_out[i + 3u] = w.w;
}

fn path_keep_surface(px: vec2<i32>, z: f32, n: vec3<f32>, material: u32) {
    let at = path_at(path_surfaces(false), 3u, px);
    rt_out[at] = bitcast<u32>(z);
    rt_out[at + 1u] = path_encode_normal(n);
    rt_out[at + 2u] = material;
}

// The surface a pixel shows, as both stages start from it.
struct PathStart {
    lobes: PathLobes,
    p: vec3<f32>,
    z: f32,
    kind: u32,
    lands: bool, // whether photons land on it
};

fn path_start(px: vec2<i32>) -> PathStart {
    let pixel = path_global(px);
    let texel = surface_unpack(textureLoad(rt_previous_hdr, pixel, 0));
    let depth = textureLoad(rt_depth, pixel, 0);
    let ray = path_ray(vec2<f32>(px), false);
    let v = -normalize(ray);
    var n = texel.normal;
    // A normal map can turn away from the eye, where no lobe is defined.
    let facing = dot(n, v);
    if (facing < 0.02) { n = normalize(n + v * (0.02 - facing)); }
    let s = path_lobes(n, v, texel.albedo * (1.0 - texel.metal), mix(vec3<f32>(0.04), texel.albedo, texel.metal), max(texel.rough, 0.045));
    if (depth <= 0.0) { return PathStart(s, vec3<f32>(0.0), 0.0, 0u, false); }
    let z = -view_pos(pixel).z;
    // Leave the surface towards the eye as well: at the foot of a wall the
    // normal alone can keep the start on the other face.
    let p = path_origin(px, false) + ray * z + (n + v) * (0.0004 * path_scale(z, false) + 0.0005);
    return PathStart(s, p, z, select(0u, PATH_OPAQUE, texel.valid), !ref_polished(texel.metal, texel.rough));
}

// The surface buffer has no room for the light channels: ask the ray scene
// for the opaque object that the pixel shows.
fn path_take_channels(px: vec2<i32>, z: f32) {
    let ray = path_ray(vec2<f32>(px), false);
    let away = length(ray);
    let near = max(0.0, 0.99 * z - 0.01);
    let h = primary_hit(path_origin(px, false) + ray * near, ray / away, (1.01 * z + 0.01 - near) * away);
    if (h.hit) { _ = take_surface(rt_instances[h.inst].albedo.w); }
}

// While direct light is being sampled the current history is still
// scratch. Mark exposed surfaces with 1, stable donors with the address
// of their old history and other pixels with 0. Neither stage writes to
// another pixel. Only the next dispatch reads a partner's classification.
fn path_priority(px: vec2<i32>, here: PathSurface) -> u32 {
    let world = path_position(px,here.z,false);
    let last = path_follow(px,world,here);
    let old = last.at;
    if old.z<=0.0 {return 1u;}
    let q = vec2<i32>(floor(old.xy));
    if any(q>=path_old_size()) {return 1u;}
    let was = path_surface(path_at(path_surfaces(true),3u,q));
    if was.z<=0.0 || !path_same(here,was,last.world,path_position(q,was.z,true)) {return 1u;}
    let at = path_at(path_history(true),6u,q);
    let age = unpack2x16float(path_word(at+4u)).x;
    if age<5.0 {return 1u;}
    if age>=12.0 && here.rough>=0.5 && abs(here.rough-was.rough)<0.03 &&
        abs(here.diffuse-was.diffuse)<0.03 && abs(here.f0-was.f0)<0.03 {return at;}
    return 0u;
}

// A rotating one-to-one pairing across the image. Every double path
// corresponds to exactly one skipped path. An odd last column works alone.
fn path_budget(px: vec2<i32>) -> u32 {
    let size = path_size();
    let span = size.x/2;
    if px.x>=2*span {return 1u;}
    let dx = i32((path_turn()*173u)%u32(span));
    let dy = i32((path_turn()*137u)%u32(size.y));
    let direction = select(-1,1,px.x<span);
    let x = (px.x+span+direction*dx)%span + select(0,span,px.x<span);
    let q = vec2<i32>(x,(px.y+size.y+direction*dy)%size.y);
    let here = path_word(path_at(path_history(false),6u,px));
    let other = path_word(path_at(path_history(false),6u,q));
    if here==1u && other>1u {return 2u;}
    if here>1u && other==1u {return 0u;}
    return 1u;
}

// First the surfaces, and the light that reaches them directly.
@compute @workgroup_size(8, 8)
fn cs_direct(@builtin(global_invocation_id) id: vec3<u32>) {
    let px = vec2<i32>(id.xy);
    if (any(px >= path_size())) { return; }
    var out = PathLight(vec3<f32>(0.0), vec3<f32>(0.0), vec2<f32>(0.0));
    path_forget(px);
    if path_flag(PATH_REVEAL) {rt_out[path_at(path_history(false),6u,px)]=0u;}
    let start = path_start(px);
    let glass=path_flag(PATH_FULL) && (rt_coverage[0] & 1u) != 0u;
    if (glass || path_flag(PATH_LAMPS)) {
        // Glass in front of what the depth holds: the pixel shows it.
        let ray = path_ray(vec2<f32>(px), false);
        let away = length(ray);
        let eye=path_origin(px,false);
        let reach=select(RT_FAR,start.z*away*0.9999,start.z>0.0);
        var lamp=LampHit(reach,0xffffffffu,vec3<f32>(0.0));
        if path_flag(PATH_LAMPS) {lamp=path_lamp_hit(eye,ray/away,reach,path_word(11u));}
        if (glass && path_glass_ahead(eye, ray / away, lamp.t)) {
            path_keep_surface(px, 0.0001, vec3<f32>(0.0, 0.0, 1.0), path_encode_material(0.0, 1.0, 0.0, PATH_GLASS));
            path_store(path_at(PATH_A, 4u, px), out);
            return;
        }
        if lamp.index!=0xffffffffu {
            path_keep_surface(px,lamp.t/away,lamp.n,path_encode_material(0.0,1.0,0.0,PATH_LAMP));
            out.specular=path_lamp_color(lamp,eye,ray/away);
            path_store(path_at(PATH_A,4u,px),out);
            return;
        }
    }
    if (start.kind == 0u) {
        path_keep_surface(px, 0.0, vec3<f32>(0.0, 0.0, 1.0), 0u);
        path_store(path_at(PATH_A, 4u, px), out);
        return;
    }
    let s = start.lobes;
    path_keep_surface(px, start.z, s.n, path_encode_material(path_luma(s.diffuse), path_luma(s.f0), s.rough, PATH_OPAQUE));
    if path_flag(PATH_REVEAL) {
        let here=path_surface(path_at(path_surfaces(false),3u,px));
        rt_out[path_at(path_history(false),6u,px)]=path_priority(px,here);
    }
    if (path_flag(PATH_CHANNELS)) { path_take_channels(px, start.z); }
    let picked = path_resample(s, start.p, px, start.z);
    for (var i = 0u; i < 3u; i++) {
        var k: u32;
        var u: vec2<f32>;
        var light: PathReflected;
        var weight = 1.0;
        if (i < 2u) {
            let moon = i == 1u;
            light = path_day(s, moon);
            if (!any(s.diffuse * light.diffuse + light.specular > vec3<f32>(0.0))) { continue; }
            k = select(0xffffffffu, PATH_MOON, moon);
            u = path_even(vec2<u32>(path_global(px)), select(71u, 1811u, moon)).xy;
        } else {
            if (picked.weight <= 0.0) { continue; }
            k = picked.light;
            u = picked.point;
            weight = picked.weight;
            light = path_shade_lamp(k, start.p, s, path_flag(PATH_LAMPS) && s.rough < 0.25);
        }
        let tint = weight * path_primary_visibility(start.p, u, k);
        out.diffuse += light.diffuse * tint;
        out.specular += light.specular * tint;
    }
    // Remote sources need not be in the receiver's local reservoir. Use
    // a rotating subset for large light lists, with inverse selection weight.
    // The sun and the moon come before them.
    if frame.openings[0].tint.w!=0.0 {
        let count=path_word(11u);
        let samples=min(count,8u);
        let q=vec2<u32>(path_global(px));
        let first=u32(path_random(q,3201u).x*f32(count));
        for(var j=0u;j<samples+2u;j++){
            let far=j<2u;
            let moon=j==1u;
            var k=0xffffffffu-j;
            var weight=1.0;
            if !far {
                k=(first+j-2u)%count;
                weight=f32(count)/f32(samples);
            }
            let sunward=select(path_sunward(),-frame.moon_dir.xyz,moon);
            let color=select(frame.sun_color.rgb,frame.moon_color.rgb,moon);
            if !hit_shares(shadow_mask(k)) || (far && !any(color>vec3<f32>(0.0))) {continue;}
            let u=path_random(q,3202u+j);
            for(var i=0u;i<16u;i++){
                let kind=frame.openings[i].tint.w;
                if kind==0.0 {break;}
                if kind<3.0 {continue;}
                let route=lamp_route(i+1u,start.p);
                var surface=s;
                surface.n=route.rotation*s.n;
                surface.v=route.rotation*s.v;
                var toward=vec3<f32>(0.0);
                var reach=RT_FAR;
                var part:PathReflected;
                if far {
                    toward=cone_dir(sunward,select(frame.soft.x,frame.moon_color.w,moon)*0.5,u);
                    part=path_reflect(surface,sunward,color);
                }else{
                    let beam=path_light_point(k,route.pos,u)-route.pos;
                    let distance=length(beam);
                    if distance<=0.002 {continue;}
                    toward=beam/distance;
                    reach=distance-0.001;
                    part=path_shade_lamp(k,route.pos,surface,path_flag(PATH_LAMPS) && s.rough<0.25);
                }
                if !any(part.diffuse+part.specular>vec3<f32>(0.0)) {continue;}
                var filter_rgb=vec3<f32>(1.0);
                if far {filter_rgb*=select(cloud_visibility(route.pos),moon_cloud_visibility(route.pos),moon);}
                filter_rgb*=lamp_filter(route,start.p,toward,reach,0.0,vec3<f32>(0.0),RefPairs(0u,0u,0u),k);
                out.diffuse+=weight*part.diffuse*filter_rgb;
                out.specular+=weight*part.specular*filter_rgb;
            }
        }
    }
    out.specular /= s.gloss;
    path_store(path_at(PATH_A, 4u, px), out);
}

// Then the light that arrives after at least one more surface. A stage of
// its own keeps fewer values alive than one shader for everything.
@compute @workgroup_size(8, 8)
fn cs_path(@builtin(global_invocation_id) id: vec3<u32>) {
    let px = vec2<i32>(id.xy);
    if (any(px >= path_size())) { return; }
    let kind = path_word(path_at(path_surfaces(false), 3u, px) + 2u) >> 24u;
    if (path_flag(PATH_INDIRECT)) { rt_out[indirect_at(px, false)] = 0u; }
    if (path_flag(PATH_GUIDING)) { guide_store(px, vec4<f32>(0.0)); }
    if (kind == 0u || kind==PATH_LAMP) { return; }
    let at = path_at(PATH_A, 4u, px);
    var out = path_light(at);
    var o = path_origin(px, false);
    let ray = path_ray(vec2<f32>(px), false);
    var count = 1u;
    let split=kind==PATH_GLASS && path_flag(PATH_SPLIT_GLASS);
    if split {count=2u;}
    var start: PathStart;
    var bounces = path_word(9u) + 1u;
    var body = vec3<f32>(1.0);
    var gloss = vec3<f32>(1.0);
    if (kind == PATH_OPAQUE) {
        if path_flag(PATH_REVEAL) {
            count=path_budget(px);
            if count==0u {
                let past=path_word(path_at(path_history(false),6u,px));
                var held=path_light(past);
                held.extra=vec2<f32>(unpack2x16float(path_word(past+4u)).y,-1.0);
                path_store(at,held);
                return;
            }
        }
        start = path_start(px);
        o = start.p;
        body = max(start.lobes.diffuse, vec3<f32>(0.0001));
        gloss = start.lobes.gloss;
        bounces -= 1u;
    }
    out.extra.y=f32(count)-1.0;
    var reuse = IndirectPick(vec2<u32>(0u), 0.0);
    var guide = vec4<f32>(0.0);
    if (path_flag(PATH_GUIDING) && kind == PATH_OPAQUE) {
        guide = guide_find(px, path_position(px, start.z, false));
    }
    for(var j=0u;j<count;j++){
        var sample_px=vec2<u32>(path_global(px))+vec2<u32>(19073u,39749u)*select(j,0u,split);
        var next = PathBounce(normalize(ray), vec3<f32>(1.0), true);
        var correction = 1.0;
        var guided = false;
        if kind==PATH_OPAQUE {
            var u=path_even(sample_px,73u);
            var turn = path_turn();
            if (j == 1u && reuse.weight > 0.0) {
                sample_px = reuse.source;
                turn -= 1u;
                u = vec3<f32>(path_even_at(sample_px, 73u, turn).xy, 1.0);
                correction = reuse.weight;
            }
            if (path_flag(PATH_GUIDING)) {
                // Draw independently of the history that chose the guide.
                u = vec3<f32>(path_random_at(sample_px, 6112u, turn), u.z);
            }
            next=path_bounce(start.lobes,u.z,u.xy);
            if (j == 0u && !next.gloss && guide.w > 0.0) {
                let s = start.lobes;
                let axis = normalize(guide.xyz);
                guided = path_random(sample_px, 6113u).x < 0.5;
                if (guided) {
                    next.dir = cone_dir(axis, GUIDE_RADIUS, u.xy);
                    let f = path_fresnel(s.f0, dot(s.v, normalize(s.v + next.dir)));
                    next.weight = s.diffuse * (vec3<f32>(1.0) - f) / (1.0 - path_gloss_chance(s));
                }
                correction = guide_weight(s.n, next.dir, axis);
            }
            if (path_flag(PATH_INDIRECT) && !next.gloss && count == 1u) {
                reuse = indirect_pick(px);
                if (reuse.weight > 0.0) { count = 2u; }
            }
        }
        if (all(next.weight <= vec3<f32>(0.0))) {continue;}
        let visible=path_flag(PATH_LAMPS) && (kind==PATH_GLASS || (next.gloss && start.lobes.rough<0.25));
        let r = path_arriving(o, next.dir, sample_px, bounces, select(0u,j+1u,split),visible,kind==PATH_OPAQUE && !next.gloss && start.lands,kind==PATH_OPAQUE);
        if (kind == PATH_GLASS && j==0u) {
            path_keep_surface(px, max(r.distance / length(ray), 0.0001), r.normal, path_encode_material(0.0, 1.0, 0.0, PATH_GLASS));
        }
        if split {
            path_glass_guide(px,j,o,next.dir,r);
            if j==0u {
                out.diffuse=path_bound(r.light);
                out.extra.x=min(r.travel,60000.0);
            }else{
                out.specular=path_bound(r.light);
                out.extra.y=min(r.travel,60000.0);
            }
            continue;
        }
        if (next.gloss) {
            out.specular += path_bound(r.light * next.weight) / (gloss*f32(count));
            out.extra.x = min(r.distance, 60000.0);
        } else {
            // The resolve applies the surface's colour after smoothing.
            if (path_flag(PATH_INDIRECT) && j == 0u && !guided) {
                let score = 1.0 + min(7.0, 4.0 * sqrt(max(0.0, path_luma(r.light) * path_float(15u))));
                rt_out[indirect_at(px, false)] = bitcast<u32>(score);
            }
            if (path_flag(PATH_GUIDING)) {
                let score = min(60000.0, path_luma(r.light) * path_float(15u));
                if (score > max(guide.w, 0.001)) {
                    guide = vec4<f32>(next.dir * min(r.distance, 10000.0), score);
                }
            }
            out.diffuse += path_bound(r.light * next.weight / body)*(correction/f32(count));
        }
    }
    if (path_flag(PATH_GUIDING)) { guide_store(px, guide); }
    path_store(at, out);
}
