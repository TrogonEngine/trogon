// Light traced from the sun and the lamps through glass and off polished
// metal until it lands on another surface: photon splatting with a fixed
// budget (after McGuire and Luebke 2009, Hardware-Accelerated Global
// Illumination by Image Space Photon Mapping). Each photon aims at one
// caster's bounding sphere. Pairs of a light and a caster share the budget.
// rt_out is the memory of caustics_data.wgsl, rt_lights all lights.
#include "rt.wgsl"
#include "spectral.wgsl"
#include "reference_glass.wgsl"
#include "reference_sources.wgsl"
#include "path_bsdf.wgsl"
#include "caustics_data.wgsl"

const CAUSTIC_FACES: u32 = 10u;

fn caustic_word(i: u32) -> u32 { return rt_out[i]; }
// Photon launch samples the source surface directly, without the LTC table.
fn path_ltc(i: u32) -> u32 { return 0u; }

// Colour records contain the picture mean. Evaluate its normalised
// radiance on the actual launch, before conversion to a spectral band.
fn photon_picture(k:u32, origin:vec3<f32>, dir:vec3<f32>)->vec3<f32> {
    let lamp=rt_lights[k];
    let kind=lamp.direction_type.w;
    let index=u32(kind*65536.0)&63u;
    if index==0u || rt_coverage[0]<=1u {return vec3<f32>(1.0);}
    if kind<1.5 {return projected_image(lamp,index,-dir,0.0);}
    let side=lamp.cone;
    let up=cross(lamp.direction_type.xyz,normalize(side.xyz));
    let delta=origin-lamp.position_range.xyz;
    let uv=vec2<f32>(dot(delta,side.xyz)/dot(side.xyz,side.xyz),-dot(delta,up)/side.w);
    return light_image(index,0.5+0.5*uv,0.0,false);
}

@compute @workgroup_size(64)
fn cs_photons(@builtin(global_invocation_id) id: vec3<u32>, @builtin(workgroup_id) group: vec3<u32>) {
    if (id.x >= caustic_word(7u)) { return; }
    let slot = CAUSTIC_PHOTONS + 8u * id.x;
    rt_out[slot + 7u] = 0u; // no radius: nothing landed
    // Sorted launch ranges can divide a workgroup between several pairs.
    var low = 0u;
    var high = caustic_word(8u);
    while (high - low > 1u) {
        let mid = (low + high) / 2u;
        if (caustic_word(CAUSTIC_PAIRS + 16u * mid) <= id.x) { low = mid; } else { high = mid; }
    }
    let pair = CAUSTIC_PAIRS + 16u * low;
    let patch_id=caustic_word(pair+11u);
    let count = caustic_word(pair + 1u);
    let k = caustic_word(pair + 2u);
    let caster = caustic_word(pair + 3u);
    let sphere = caustic_row(pair + 4u);
    // One sequence runs on over the frames (Roberts 2018), so that together
    // they cover the sphere ever more evenly.
    let mode = caustic_word(14u);
    let offline = mode >= 2u;
    let spectral = mode == 3u;
    let beams=offline && caustic_word(1u)!=0u;
    let segment=caustic_word(1u)+id.x*10u;
    if beams {rt_out[segment+3u]=0u;}
    // In a reference map the bands share a launch and scattering choices.
    // A neutral surface then stays neutral even with sparse photons.
    let ray = select(id.x, id.x / 16u, spectral);
    var index = id.x - caustic_word(pair) + (caustic_word(4u) & 1023u) * count;
    if (spectral) { index /= 16u; }
    let shift = hash2(vec2<u32>(k, caster), 5u+patch_id*719u);
    let u = fract(shift + vec2<f32>(f32((index * 3242174889u) >> 8u), f32((index * 2447445414u) >> 8u)) / 16777216.0);
    let r0 = hash2(vec2<u32>(ray, caustic_word(4u)), 11u);
    var basis = vec3<f32>(0.0);
    var nm = 0.0;
    if (spectral) {
        let band = (id.x + caustic_word(0u)) & 15u;
        let at = 400.0 + 20.0 * f32(band);
        nm = mix(max(400.0, at - 10.0), min(700.0, at + 10.0), hash2(vec2<u32>(id.x, caustic_word(4u)), 13u).x);
        basis = spectral_basis(band);
    }

    var o: vec3<f32>;
    var d: vec3<f32>;
    var light: vec3<f32>;
    var spread: f32; // splat radius, or for a lamp per metre
    let sun = k == 0xffffffffu;
    let sky=k==0xfffffffcu;
    let mesh=k==0xfffffffdu;
    let sources=caustic_word(CAUSTIC_PHOTONS-1u);
    let extra=hash2(vec2<u32>(ray,caustic_word(4u)),387u);
    if (sun || sky) {
        var l = path_sunward();
        var radiation=frame.sun_color.rgb;
        if sky {
            var n=0u;
            var map_at=0u;
            if sources!=0u {
                n=rt_out[sources+1u];
                map_at=sources+2u+3u*rt_out[sources];
            }
            let y=2.0*r0.x-1.0;
            let axis=sqrt(max(0.0,1.0-y*y));
            l=vec3<f32>(cos(6.2831853*r0.y)*axis,y,sin(6.2831853*r0.y)*axis);
            var pdf=0.07957747155;
            if n>0u {
                if extra.x<0.95 {l=source_sky(map_at,n,extra.y,r0);}
                pdf=0.05*pdf+0.95*source_sky_pdf(map_at,n,l);
            }
            radiation=textureSampleLevel(rt_irradiance,rt_sampler,l,0,0.0).rgb*(frame.env.x/pdf);
            d=-l;
        }else{
            d = -cone_dir(l, frame.soft.x * 0.5, r0);
        }
        let t = normalize(cross(l, select(vec3<f32>(0.0, 1.0, 0.0), vec3<f32>(1.0, 0.0, 0.0), abs(l.y) > 0.9)));
        let q = sqrt(u.x) * sphere.w;
        o = sphere.xyz + (t * cos(6.2831853 * u.y) + cross(l, t) * sin(6.2831853 * u.y)) * q - d * (sphere.w * 1.01 + 0.001);
        light = ref_spectrum(radiation, basis) * (3.14159265 * sphere.w * sphere.w / f32(count));
        if sun {light*=cloud_visibility(o);}
        spread = sphere.w * sqrt(3.14159265 / f32(count));
    } else {
        var area=false;
        var triangle=0u;
        if mesh {
            triangle=source_bin(sources+2u,rt_out[sources],3u,extra.x);
            o=source_triangle(sources+2u,triangle,r0);
        }else{
            if offline && !light_shadows(k) {return;}
            area=rt_lights[k].direction_type.w>=1.5;
            if offline && caustic_word(15u)==0u && !area {
                o=rt_lights[k].position_range.xyz;
            }else{o=path_light_point(k,sphere.xyz,r0);}
        }
        let to = sphere.xyz - o;
        let away = length(to);
        // The cone that holds the sphere, or all directions from inside it.
        var least = -1.0;
        if (away > sphere.w * 1.0001) { least = sqrt(1.0 - (sphere.w * sphere.w) / (away * away)); }
        var axis = to / max(away, 0.0001);
        if away<0.0001 {axis=vec3<f32>(0.0,1.0,0.0);}
        // 1 - cosine keeps its precision for a small sphere far away.
        let lift = u.x * (1.0 - least);
        let side = sqrt(max(0.0, lift * (2.0 - lift)));
        let t = normalize(cross(axis, select(vec3<f32>(0.0, 1.0, 0.0), vec3<f32>(1.0, 0.0, 0.0), abs(axis.y) > 0.9)));
        d = normalize(axis * (1.0 - lift) + (t * cos(6.2831853 * u.y) + cross(axis, t) * sin(6.2831853 * u.y)) * side);
        let angle = 6.2831853 * (1.0 - least) / f32(count);
        if mesh {
            let at=sources+2u+3u*triangle;
            let material=rt_instances[rt_out[at+1u]];
            let uv=vec2<f32>(1.0-r0.y,r0.y)*sqrt(r0.x);
            let emitter=Hit(0.0,rt_out[at+1u],rt_out[at+2u],true,uv);
            let emitted=material.emission.rgb*ray_map(emitter,8u,16u)*hit_coverage(emitter).x;
            // Distance one converts solid angle density back to inverse
            // projected area. Each triangle is sampled by emitted power.
            let projected=1.0/max(1e-15,source_pdf(sources+2u,triangle,d,1.0));
            light=ref_spectrum(emitted,basis)*(angle*projected*ref_curve(material.offsets.w,1u,nm,1.0));
            o+=0.0001*d;
        }else if area {
            let shape=rt_lights[k].direction_type;
            let kind=u32(shape.w+0.5);
            let side=rt_lights[k].cone;
            let cosine=dot(shape.xyz,d);
            let facing=select(max(0.0,cosine),abs(cosine),(kind&1u)!=0u);
            var projected=select(4.0,3.14159265,kind>=4u)*length(side.xyz)*side.w*facing;
            if is_tube(shape.w) {
                let axial=dot(normalize(side.xyz),d);
                projected=4.0*max(0.0,length(side.xyz)-side.w)*side.w*sqrt(max(0.0,1.0-axial*axial))+3.14159265*side.w*side.w;
            }
            light=ref_spectrum(rt_lights[k].color_shadow.rgb*photon_picture(k,o,d),basis)*(angle*projected*0.318309886);
        }else{
            var gain=1.0;
            if rt_lights[k].cone.w>=0.0 {gain=beam_attenuation(rt_lights[k],-d);}
            else if rt_coverage[0]>1u {gain=projector_gain(rt_lights[k],-d);}
            light = ref_spectrum(rt_lights[k].color_shadow.rgb*photon_picture(k,o,d), basis) * (angle * gain);
            if (rt_lights[k].direction_type.w > 0.5) {
            let spot = clamp((dot(d, rt_lights[k].direction_type.xyz) - rt_lights[k].cone.x) * rt_lights[k].cone.y, 0.0, 1.0);
                light *= spot * spot;
            }
        }
        spread = sqrt(angle);
    }
    if spectral && !mesh {
        let slot=select(select(k+3u,1u,sun),0u,sky);
        light*=source_spectrum(caustic_word(2u),slot,nm);
    }
    // The picture and its reference reflect a lamp's light without dividing
    // by pi. Meshes and the sky have radiance, which needs that share.
    if (mesh || sky) && (!offline || caustic_word(15u)!=0u) {light*=0.318309886;}
    if (all(light <= vec3<f32>(0.0))) { return; }

    var media: array<u32, 4>;
    var depth = 0u;
    var travelled = 0.0;
    var bent = false;
    var shells = 0u;
    var hops = 0u;
    let channels = shadow_mask(k);
    let opaque = (rt_coverage[0] & 1u) == 0u;
    let pairs = RefPairs(CAUSTIC_PAIRS + 2u, caustic_word(8u), 16u);
    // The straight way from the light to the caster starts here, or beyond
    // the launch sphere for the sun and the sky.
    var start = o;
    ref_target = caster + 1u;
    var beyond_sphere = sun || sky;
    // What the light passes straight takes none of the caster's faces.
    for (var step = 0u; step < CAUSTIC_FACES + min(shells, 24u); step++) {
        let medium = media[depth];
        var h:Hit;
        // Openings consume distance, not a scattering event. Limit hops
        // across the entire path, even if a mirror lies between two doors.
        loop {
            h=ref_hit(o,d,vec2<u32>(ray,caustic_word(4u)),97u*step,medium);
            var leg=RayLeg(o,d,vec3<f32>(1.0),0.0,vec3<f32>(0.0));
            if medium==0u && frame.openings[0].tint.w!=0.0 {
                leg=ray_opening(o,d,h.t,hash2(vec2<u32>(ray,caustic_word(4u)),97u*step+13u*hops));
            }
            let opened=leg.distance!=0.0;
            if step==shells && (opened || (h.hit && h.inst==caster)) && (beyond_sphere || !opaque) {
                // The tint of panes on the way. Another caster there already
                // sends its photons through this one: do not launch them twice.
                let way=select(h.t,leg.distance,opened);
                let margin=0.0001+0.00001*way;
                let reach=select(dot(o-start,d)+way-2.0*margin,RT_FAR,beyond_sphere);
                light*=ref_light_visibility(o+d*(way-margin),-d,reach,nm,basis,pairs,k);
                if all(light<=vec3<f32>(0.0)) {return;}
                beyond_sphere=false;
            }
            if !opened {break;}
            if hops==4u {return;}
            hops++;
            travelled+=leg.distance+0.001;
            light*=ref_spectrum(leg.gain,basis);
            o=leg.start;
            d=leg.direction;
            start=o;
        }
        if beams && bent && medium==0u {
            // Keep the last free segment, including a ray that escapes
            // the scene. The first opaque receiver ends its contribution.
            var reach=select(RT_FAR,h.t,h.hit);
            if !sun && !sky && !mesh {reach=min(reach,rt_lights[k].position_range.w-travelled);}
            var energy=light;
            if spectral {energy*=spectral_response((id.x+caustic_word(0u))&15u);}
            rt_out[segment+3u]=bitcast<u32>(reach);
            rt_out[segment]=bitcast<u32>(o.x);
            rt_out[segment+1u]=bitcast<u32>(o.y);
            rt_out[segment+2u]=bitcast<u32>(o.z);
            rt_out[segment+4u]=bitcast<u32>(d.x);
            rt_out[segment+5u]=bitcast<u32>(d.y);
            rt_out[segment+6u]=bitcast<u32>(d.z);
            rt_out[segment+7u]=bitcast<u32>(energy.x);
            rt_out[segment+8u]=bitcast<u32>(energy.y);
            rt_out[segment+9u]=bitcast<u32>(energy.z);
        }
        if (!h.hit) { return; }
        travelled += h.t;
        // Such as the bulb around a lamp, or, also beyond the caster, what
        // the light must not reach.
        if ((!bent && ref_shadowless(h)) || excluded_blocker(h, channels)) {
            if (medium != 0u) { light *= ref_absorption(medium, h.t, basis, nm); }
            o += d * past_hit(h.t);
            shells++;
            continue;
        }
        if (step == shells && h.inst != caster) {
            // Glass such as a window pane lets the light on to the caster.
            // The straight way back then says how much of it.
            if (ref_glass(h) == 0u) { return; }
            o += d * past_hit(h.t);
            shells++;
            continue;
        }
        let pos = o + d * h.t;
        // Launch spheres overlap. Only the patch containing the first
        // interface owns this photon, even if it exits a different patch.
        if step==shells && patch_id!=0u {
            if any(pos<caustic_row(pair+8u).xyz) || any(pos>=caustic_row(pair+12u).xyz) {return;}
        }
        var n = hit_normal(h);
        let front = dot(n, d) < 0.0;
        if (!front) { n = -n; }
        let m = rt_instances[h.inst];
        let mr = ray_map(h, 9u, 2u);
        let g = ref_glass(h);
        if (medium != 0u) { light *= ref_absorption(medium, h.t,basis,nm); }
        let bias = max(0.00003, 0.000002 * h.t);
        let r = hash2(vec2<u32>(ray, caustic_word(4u)), 97u * step + 31u);
        if (g != 0u) {
            let thickness = ref_value(g + 2u);
            let sheet = thickness >= 0.0;
            let entering = front || sheet;
            // What a body does not transmit it scatters: that ends here.
            if (entering && r.x >= ref_transmission(g, mr)) { return; }
            if (mode == 1u && nm == 0.0 && !sheet && (ref_value(g + 1u) > 0.0 || (rt_coverage[g-6u] & 0x0f000000u) != 0u)) {
                let band = (id.x + caustic_word(4u)) & 15u;
                let at = 400.0 + 20.0 * f32(band);
                nm = mix(max(400.0, at - 10.0), min(700.0, at + 10.0), fract(r.x * 61.0));
                basis = spectral_basis(band);
                light = dot(light, basis) * spectral_response(band);
            }
            var incident = ref_ior(medium, nm);
            var beyond = ref_ior(g, nm);
            if (!entering) {
                if (depth == 0u) { incident = beyond; light *= ref_absorption(g, h.t,basis,nm); }
                beyond = ref_ior(media[max(1u, depth) - 1u], nm);
            }
            let eta = incident / beyond;
            let facet = ref_facet(n, d, eta, sheet, take_surface(m.albedo.w) * mr.g, hash2(vec2<u32>(ray,caustic_word(4u)),97u*step+73u));
            // A coating reflects different fractions of each channel. One
            // event stands for all three, and the light makes up for it.
            var reflected=vec3<f32>(facet.fresnel.x);
            if entering {reflected=coated_glass(h,eta,-dot(d,facet.normal),facet.fresnel.x,nm,sheet && facet.alpha==0.0);}
            let chance=dot(reflected,vec3<f32>(0.33333333));
            let back=r.y<chance;
            light*=select((vec3<f32>(1.0)-reflected)/max(1e-10,1.0-chance),reflected/max(1e-10,chance),back);
            let exit=ref_walk(facet,d,n,eta,sheet,back,vec2<u32>(ray,caustic_word(4u)),97u*step);
            d=exit.dir;
            o=pos+select(n,-n,exit.through)*bias;
            if exit.through && entering {light*=ref_spectrum(clamp(m.albedo.rgb*surface_color(h).rgb*ray_map(h,7u,1u),vec3<f32>(0.0),vec3<f32>(1.0)),basis)*ref_curve(m.offsets.w,0u,nm,1.0);}
            if sheet {
                light*=ref_absorption(g,exit.distance*thickness,basis,nm);
                o+=exit.offset*thickness;
            }else if exit.through {
                if entering && depth<3u {depth++;media[depth]=g;}
                else if !entering && depth>0u {depth--;}
            }
            bent = true;
            continue;
        }
        let metal = clamp(m.emission.w * mr.b, 0.0, 1.0);
        let rough = clamp(take_surface(m.albedo.w) * mr.g, 0.045, 1.0);
        if (ref_polished(metal, rough)) {
            let tint = clamp(m.albedo.rgb * surface_color(h).rgb * ray_map(h,7u,1u), vec3<f32>(0.0), vec3<f32>(1.0)) * ref_curve(m.offsets.w,0u,nm,1.0);
            let conductor=conductor_power(m.offsets.w,nm,1.0,1.0);
            let optical=select(tint,vec3<f32>(conductor),conductor>=0.0);
            let f0 = ray_f0(mix(vec3<f32>(0.04), optical, metal), -dot(n, d), ray_film(h), nm);
            let next = path_bounce(path_lobes(n, -d, vec3<f32>(0.0), f0, rough), 0.0, r);
            if (all(next.weight <= vec3<f32>(0.0))) { return; }
            light *= ref_spectrum(next.weight, basis);
            d = next.dir;
            o = pos + n * bias;
            bent = true;
            continue;
        }
        // Light that arrives straight is the lamps' own shading.
        if (!bent) { return; }
        if (sun || sky) { spread = spread * 1.6; }
        else if mesh {spread=spread*travelled*1.6;}
        else {
            // The lamp's range counts along the whole path.
            let f = travelled * travelled / (rt_lights[k].position_range.w * rt_lights[k].position_range.w);
            if (f >= 1.0) { return; }
            light *= (1.0 - f * f) * (1.0 - f * f);
            spread = spread * travelled * 1.6;
        }
        rt_out[slot] = bitcast<u32>(pos.x);
        rt_out[slot + 1u] = bitcast<u32>(pos.y);
        rt_out[slot + 2u] = bitcast<u32>(pos.z);
        rt_out[slot + 3u] = bitcast<u32>(light.r);
        rt_out[slot + 4u] = bitcast<u32>(light.g);
        rt_out[slot + 5u] = bitcast<u32>(light.b);
        rt_out[slot + 6u] = caustic_encode_normal(n);
        rt_out[slot + 7u] = select(bitcast<u32>(spread), h.inst + 1u, offline);
        return;
    }
}
