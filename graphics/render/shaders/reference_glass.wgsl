// The optional dielectric record follows the twelve coverage words.
// Slot zero denotes the surrounding air.
fn ref_glass(h: Hit) -> u32 {
    let header = rt_instances[h.inst].offsets.w;
    if header == 0u { return 0u; }
    return select(0u, header + 12u, (rt_coverage[header + 6u] & 0x40000000u) != 0u);
}

// Whether the material casts no shadows (MaterialDesc.NoCastShadows). Only
// set while traced lighting, caustics or a scene reference need it.
fn ref_shadowless(h: Hit) -> bool {
    let header = rt_instances[h.inst].offsets.w;
    return header != 0u && (rt_coverage[header + 6u] & 0x10000000u) != 0u;
}

fn ref_value(i: u32) -> f32 {
    return bitcast<f32>(rt_coverage[i]);
}

// Presence bits in the coverage header. Missing curves consume
// no storage. Interpolate at the actual jittered wavelength.
fn ref_curve(header: u32, channel: u32, nm: f32, fallback: f32) -> f32 {
    if header == 0u || nm == 0.0 { return fallback; }
    let flags = rt_coverage[header+6u];
    let mask = ray_spectral_mask(flags);
    let flag = 1u << channel;
    if (mask & flag) == 0u { return fallback; }
    let first = header + select(12u,19u,(flags & 0x40000000u)!=0u);
    let at = first + 16u * countOneBits(mask & (flag-1u));
    let x = clamp((nm-400.0)*0.05,0.0,15.0);
    let i = min(u32(x),14u);
    return mix(ref_value(at+i),ref_value(at+i+1u),x-f32(i));
}

// Unpolarized complex Fresnel reflectance. Evaluate the real and
// imaginary parts of sqrt((n+i*k)^2 - sin(theta)^2) without a
// complex-number type. A negative result selects the ordinary material.
fn conductor_power(header:u32,nm:f32,cosine:f32,medium:f32)->f32 {
    if nm==0.0 || header==0u || (rt_coverage[header+6u]&0x00040000u)==0u {return -1.0;}
    let n=ref_curve(header,4u,nm,1.0)/medium;
    let k=ref_curve(header,5u,nm,0.0)/medium;
    let c=clamp(cosine,0.000001,1.0);
    let s2=1.0-c*c;
    let x=n*n-k*k-s2;
    let a2b2=sqrt(x*x+4.0*n*n*k*k);
    let twice=2.0*c*sqrt(max(0.0,0.5*(a2b2+x)));
    let rs=(a2b2+c*c-twice)/(a2b2+c*c+twice);
    let v=c*c*a2b2+s2*s2;
    let rp=rs*(v-twice*s2)/max(1e-12,v+twice*s2);
    return clamp(0.5*(rs+rp),0.0,1.0);
}

// The zero basis is the RGB integrator. Evaluate spectra before multiplying
// independent filters, particularly for the light and its shadow.
fn ref_spectrum(rgb: vec3<f32>, basis: vec3<f32>) -> vec3<f32> {
    if any(basis > vec3<f32>(0.0)) { return vec3<f32>(dot(rgb, basis)); }
    return rgb;
}

fn ref_ior(g: u32, nm: f32) -> f32 {
    if g == 0u { return 1.0; }
    let nd = ref_value(g);
    if nm == 0.0 { return nd; }
    // Two-term Cauchy fit to the F, d and C lines (KHR_materials_dispersion).
    let fitted = max(1.0, nd + ref_value(g + 1u) * (523655.0 / (nm * nm) - 1.5168));
    return ref_curve(g-12u,3u,nm,fitted);
}

fn ref_absorption(g: u32, distance: f32, basis: vec3<f32>, nm: f32) -> vec3<f32> {
    let sigma = vec3<f32>(ref_value(g+4u), ref_value(g+5u), ref_value(g+6u));
    if nm > 0.0 {
        return vec3<f32>(exp(-distance * ref_curve(g-12u,2u,nm,dot(sigma,basis))));
    }
    return exp(-distance * ref_spectrum(sigma, basis));
}

fn ref_transmission(g: u32, mr: vec3<f32>) -> f32 {
    let mapped = (rt_coverage[g-6u] & 0x20000000u) != 0u;
    return ref_value(g+3u) * select(1.0, mr.r, mapped);
}

// Return unpolarized dielectric reflectance and the transmitted cosine.
// eta is the incident index divided by the transmitted index.
fn ref_fresnel(c: f32, eta: f32, sheet: bool) -> vec2<f32> {
    if eta == 1.0 { return vec2<f32>(0.0, c); }
    let sin2 = eta*eta * max(0.0, 1.0 - c*c);
    if sin2 >= 1.0 { return vec2<f32>(1.0, 0.0); }
    let t = sqrt(1.0 - sin2);
    let s = (eta*c-t) / (eta*c+t);
    let p = (c-eta*t) / (c+eta*t);
    let r = 0.5 * (s*s + p*p);
    // Combine the two parallel faces and repeated internal reflections.
    return vec2<f32>(select(r, 2.0*r/(1.0+r), sheet), t);
}

// Sample the same visible GGX facets for camera and photon paths. Keep
// the polished limit in sync with the opaque BRDF. The geometric normal
// still controls crossing, ray offsets and the stack of nested media.
struct GlassFacet {
    normal: vec3<f32>,
    fresnel: vec2<f32>,
    alpha: f32,
    inside: vec3<f32>,
};

fn ref_facet(n: vec3<f32>, d: vec3<f32>, eta: f32, sheet: bool, rough: f32, u: vec2<f32>) -> GlassFacet {
    var m = n;
    var alpha = 0.0;
    if rough > 0.045 && eta != 1.0 {
        alpha = min(1.0, rough * rough);
        m = visible_normal(d, n, alpha, u);
    }
    let c = clamp(-dot(m,d), 0.0, 1.0);
    // A polished sheet sums its internal reflections analytically.
    // The rough walk below samples the back face explicitly.
    let f = ref_fresnel(c, eta, sheet && alpha==0.0);
    var inside = d;
    if f.x < 1.0 { inside = normalize(eta*d + (eta*c - f.y)*m); }
    return GlassFacet(m, f, alpha, inside);
}

// The incident masking term cancels the visible-normal sampling density.
// The outgoing Smith term is the probability of leaving the microsurface.
fn ref_escape(alpha: f32, cosine: f32) -> f32 {
    if alpha == 0.0 { return 1.0; }
    if cosine <= 0.0 { return 0.0; }
    let a2 = alpha * alpha;
    return 2.0*cosine / (cosine + sqrt(a2 + (1.0-a2)*cosine*cosine));
}

struct GlassExit {
    dir:vec3<f32>,
    through:bool,
    offset:vec3<f32>,
    distance:f32,
};

// GGX visible normals by spherical-cap sampling. Inside the rough
// interface even a direction above the horizon may hit another facet.
fn ref_next_facet(d:vec3<f32>,n:vec3<f32>,alpha:f32,u:vec2<f32>)->vec3<f32>{
    let h=dot(-d,n);
    let eye=normalize((-d-n*h)*alpha+n*h);
    let z=1.0-u.x*(1.0+dot(eye,n));
    let t=normalize(cross(n,select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(n.y)>0.9)));
    let phi=6.2831853*u.y;
    let m=eye+n*z+sqrt(max(0.0,1.0-z*z))*(t*cos(phi)+cross(n,t)*sin(phi));
    return normalize(m*alpha+n*((1.0-alpha)*max(0.0,dot(n,m))+1e-7));
}

// Follow masked rays through successive facets. The medium stack changes
// only on final escape. Sheet distances and offsets are in thickness units.
fn ref_walk(facet:GlassFacet,d:vec3<f32>,n:vec3<f32>,eta:f32,sheet:bool,
            reflected:bool,pixel:vec2<u32>,seed:u32)->GlassExit{
    var original=reflected;
    var ray=select(facet.inside,reflected_direction(d,facet.normal),reflected);
    var offset=vec3<f32>(0.0);
    var distance=0.0;
    if facet.alpha==0.0 {
        if sheet && !original {
            distance=1.0/max(facet.fresnel.y,1e-5);
            offset=ray*distance;
            ray=d;
        }
        return GlassExit(ray,!original,offset,distance);
    }
    for(var j=0u;j<16u;j++){
        let k=seed+15731u+4u*j;
        let random=hash2(pixel,k);
        let side=select(-n,n,original);
        let cosine=dot(side,ray);
        if random.x<ref_escape(facet.alpha,cosine) {
            if original || !sheet {return GlassExit(ray,!original,offset,distance);}
            // The sheet's back interface is flat. Internal reflection
            // returns to the rough side and pays both absorption legs.
            let run=1.0/max(cosine,1e-5);
            offset+=ray*run;
            distance+=run;
            let back=ref_fresnel(cosine,1.0/eta,false);
            if hash2(pixel,k+2u).x>=back.x {
                ray=normalize(ray/eta+(cosine/eta-back.y)*n);
                return GlassExit(ray,true,offset,distance);
            }
            ray=reflected_direction(ray,n);
            distance+=run;
            offset+=ray*run;
        }
        let m=ref_next_facet(ray,side,facet.alpha,hash2(pixel,k+1u));
        let ratio=select(1.0/eta,eta,original);
        let c=clamp(-dot(m,ray),0.0,1.0);
        let f=ref_fresnel(c,ratio,false);
        if random.y<f.x {
            ray=reflected_direction(ray,m);
        }else{
            original=!original;
            ray=normalize(ratio*ray+(ratio*c-f.y)*m);
        }
    }
    // A bounded diffuse tail prevents an unbounded loop under repeated
    // total internal reflection while retaining the surviving energy.
    ray=cosine_dir(select(-n,n,original),hash2(pixel,seed+15803u));
    if sheet && !original {
        offset-=n;
        distance+=1.0;
    }
    return GlassExit(ray,!original,offset,distance);
}

// Alpha is surface coverage, separate from optical transmission. Ignore
// other forward blends just as primary_hit does for the guide buffers.
// Zero on real-time and photon paths.
var<private> deep_limit:u32;
// The camera keeps ordinary blended meshes in its raster pass. Secondary
// and film rays instead sample their coverage as a diffuse surface.
var<private> trace_blends:bool;
fn ref_hit(o: vec3<f32>, d: vec3<f32>, pixel: vec2<u32>, seed: u32, medium: u32) -> Hit {
    var distance = 0.0;
    for (var layer = 0u; layer < 24u && distance < RT_FAR; layer++) {
        var h = raw_trace(o + d*distance, d, RT_FAR-distance, false);
        if !h.hit { break; }
        h.t += distance;
        let mask = hit_coverage(h);
        if mask.y >= 0.0 {
            if mask.x > 0.0 { return h; }
        } else {
            let g = ref_glass(h);
            let accept=hash2(pixel,seed+layer*137u).x < mask.x;
            if (g!=0u && medium==g) || ((g!=0u || deep_limit>0u || trace_blends) && accept) {return h;}
        }
        distance = past_hit(h.t);
    }
    return Hit(RT_FAR, 0u, 0u, false, vec2<f32>(0.0));
}

#ifdef RAY_VOLUMES
var<private> flight_light:vec3<f32>;

// Invert the Henyey-Greenstein CDF around the incoming ray. At zero
// anisotropy the cosine is uniform on the entire sphere.
fn ref_phase_direction(axis:vec3<f32>,g:f32,u:vec2<f32>)->vec3<f32>{
    var cosine=2.0*u.x-1.0;
    if abs(g)>0.001 {
        let ratio=(1.0-g*g)/(1.0-g+2.0*g*u.x);
        cosine=clamp((1.0+g*g-ratio*ratio)/(2.0*g),-1.0,1.0);
    }
    let t=normalize(cross(axis,select(vec3<f32>(0,1,0),vec3<f32>(1,0,0),abs(axis.y)>0.9)));
    let a=6.2831853*u.y;
    return normalize(axis*cosine+sqrt(max(0.0,1.0-cosine*cosine))*(t*cos(a)+cross(axis,t)*sin(a)));
}
#endif

fn ref_transport(start:vec3<f32>,dir:vec3<f32>,pixel:vec2<u32>,seed:u32,medium:u32)->TransportHit{
#ifdef RAY_VOLUMES
    flight_light=vec3<f32>(0.0);
#endif
    var leg=RayLeg(start,dir,vec3<f32>(1.0),0.0,vec3<f32>(0.0));
    for(var hop=0u;hop<=4u;hop++){
        let h=ref_hit(leg.start,leg.direction,pixel,seed,medium);
        let next=ray_opening(leg.start,leg.direction,h.t,hash2(pixel,seed+977u*hop+197u));
#ifdef RAY_VOLUMES
        let reach=select(h.t,next.distance,next.distance>0.0 && hop<4u);
        let fog=ray_medium(leg.start,leg.direction,reach,hash2(pixel,seed+977u*hop).x);
#ifdef REFERENCE_DEEP
        if deep_camera {deep_remaining*=fog.w;}
#endif
        flight_light+=leg.gain*fog.rgb;
        leg.gain*=fog.w;
        if volume_event.w>0.0 {
            return TransportHit(leg,Hit(volume_event.w,0u,0u,false,vec2<f32>(0.0)));
        }
#endif
        if next.distance==0.0 || hop==4u{return TransportHit(leg,h);}
        leg=RayLeg(next.start,next.direction,leg.gain*next.gain,leg.distance+next.distance,leg.backing+leg.gain*next.backing);
    }
    return TransportHit(leg,Hit(RT_FAR,0u,0u,false,vec2<f32>(0.0)));
}

// A coated entrance reflects different fractions of each channel.
// Select one event for all three and compensate it by the RGB weight.
// pane says that bare sums both faces of a sheet. The film is on the first
// alone: add what the bare second face returns through it, as lit.wgsl does.
fn coated_glass(h:Hit,eta:f32,cosine:f32,bare:f32,nm:f32,pane:bool)->vec3<f32>{
    let film=ray_film(h);
    if film.x<=0.0 || film.z<=0.0 || bare>=1.0 {return vec3<f32>(bare);}
    let r=(1.0-eta)/(1.0+eta);
    var coat=film_fresnel_at(clamp(cosine,0.0,1.0),vec3<f32>(r*r),film,nm);
    if pane {
        let back=bare/(2.0-bare);
        let past=vec3<f32>(1.0)-coat;
        coat+=past*past*back/(vec3<f32>(1.0)-coat*back);
    }
    return mix(vec3<f32>(bare),coat,film.x);
}

// The dispatch header and the sorted photon grid each store adjacent
// light and caster slots, with a different record stride.
struct RefPairs {
    first: u32,
    count: u32,
    stride: u32,
};

// Direct light connections stay straight. Account for Fresnel losses,
// tint and attenuation along the shadow segment, without focusing caustics.
fn ref_visibility(o: vec3<f32>, d: vec3<f32>, reach: f32, nm: f32, basis: vec3<f32>, light: u32) -> vec3<f32> {
    return ref_light_visibility(o,d,reach,nm,basis,RefPairs(0u,0u,0u),light);
}

// Suppress straight transmission only for a light and glass instance
// actually assigned photons. Another lamp or a thin pane keeps its tint.
fn ref_mapped(pairs: RefPairs, light: u32, inst: u32) -> bool {
    for (var i = 0u; i < pairs.count; i++) {
        let at = pairs.first + pairs.stride*i;
        if rt_out[at] == light && rt_out[at+1u] == inst { return true; }
    }
    return false;
}

// Whether an instance has photons from any light.
fn ref_caster(pairs: RefPairs, inst: u32) -> bool {
    for (var i = 0u; i < pairs.count; i++) {
        if rt_out[pairs.first+pairs.stride*i+1u] == inst { return true; }
    }
    return false;
}

// Metal that reflects photons. They land on every other opaque surface.
// Rougher metal spreads its light too far to be worth photons.
fn ref_polished(metal: f32, rough: f32) -> bool {
    return metal > 0.5 && rough < 0.35;
}

// Instance plus one that a straight way leaves out: a photon has already
// chosen between the faces and the gaps of the caster it aims at.
var<private> ref_target: u32;

fn ref_light_visibility(o: vec3<f32>, d: vec3<f32>, reach: f32, nm: f32, basis: vec3<f32>, pairs: RefPairs, light: u32) -> vec3<f32> {
    let channels = shadow_mask(light);
    let opaque = (rt_coverage[0] & 1u) == 0u;
    var distance = 0.0;
    var transmittance = vec3<f32>(1.0);
#ifndef RAY_VOLUMES
#ifndef REFERENCE_CONNECT
    if frame.ray_splats!=0u {transmittance*=splat_transmittance(o,d,reach);}
#endif
#endif
    var entry = 0.0;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        let h = raw_trace(o+d*distance,d,reach-distance,opaque && channels==0u);
        if !h.hit { break; }
        if ref_shadowless(h) || excluded_blocker(h,channels) || h.inst+1u==ref_target {
            distance = past_hit(distance+h.t);
            continue;
        }
        if opaque { return vec3<f32>(0.0); }
        let mask = hit_coverage(h);
        let g = ref_glass(h);
        var filter_rgb = vec3<f32>(0.0);
        if g != 0u && mask.x > 0.0 && !ref_mapped(pairs,light,h.inst) {
            let ior = ref_ior(g,nm);
            let thickness = ref_value(g+2u);
            let sheet = thickness >= 0.0;
            let cosine = clamp(-dot(hit_normal(h),d),-1.0,1.0);
            let entering = cosine >= 0.0 || sheet;
            // Straight light connections give the exterior direction at
            // both faces. Evaluate the exit in reverse by reciprocity.
            // Using this angle inside the glass would cause false TIR.
            let f = ref_fresnel(abs(cosine),1.0/ior,sheet);
            filter_rgb = vec3<f32>(1.0-f.x);
            if entering {
                // Match the camera path. A sheet or the outer entrance
                // of a solid has the coating. The solid exit is bare.
                filter_rgb = vec3<f32>(1.0) - coated_glass(h,1.0/ior,abs(cosine),f.x,nm,sheet);
                let maps=ray_maps(h,3u);
                let tint = rt_instances[h.inst].albedo.rgb * surface_color(h).rgb * maps.base;
                filter_rgb *= ref_spectrum(tint,basis) * ref_curve(g-12u,0u,nm,1.0) * ref_transmission(g,maps.mr);
                if !sheet { entry = distance+h.t; }
            }
            if sheet || !entering {
                let path = select(max(0.0,distance+h.t-entry),thickness/max(f.y,0.00001),sheet);
                filter_rgb *= ref_absorption(g,path,basis,nm);
            }
        }
        transmittance *= mix(vec3<f32>(1.0), filter_rgb, mask.x);
        if all(transmittance < vec3<f32>(0.0001)) { break; }
        distance = past_hit(distance+h.t);
    }
    return transmittance;
}

// Packet effects share the ray coverage atlas. Each integrator stores a
// copy of the particle hierarchy after its own output section.
fn ray_effects(o:vec3<f32>,d:vec3<f32>,reach:f32,root:u32)->vec4<f32>{
    var light=vec4<f32>(0.0);
    var distance=0.0;
    for(var i=0u;i<24u && distance<reach;i++){
        let origin=o+distance*d;
        let card=ray_card(origin,d,reach-distance,root);
        if frame.ray_splats!=0u{
            let length_to_hit=select(reach-distance,card.distance,card.distance>0.0);
            light+=(1.0-light.a)*trace_splats(origin,d,length_to_hit);
        }
        if card.distance<=0.0 || light.a>=0.999 {break;}
        light+=(1.0-light.a)*card.color;
        distance=past_hit(distance+card.distance);
    }
    return light;
}
