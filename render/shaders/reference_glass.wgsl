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

// Four presence bits in the coverage header. Missing curves consume
// no storage. Interpolate at the actual jittered wavelength.
fn ref_curve(header: u32, channel: u32, nm: f32, fallback: f32) -> f32 {
    if header == 0u || nm == 0.0 { return fallback; }
    let flags = rt_coverage[header+6u];
    let mask = (flags >> 24u) & 15u;
    let flag = 1u << channel;
    if (mask & flag) == 0u { return fallback; }
    let first = header + select(12u,19u,(flags & 0x40000000u)!=0u);
    let at = first + 16u * countOneBits(mask & (flag-1u));
    let x = clamp((nm-400.0)*0.05,0.0,15.0);
    let i = min(u32(x),14u);
    return mix(ref_value(at+i),ref_value(at+i+1u),x-f32(i));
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
    let f = ref_fresnel(c, eta, sheet);
    var inside = d;
    if f.x < 1.0 { inside = normalize(eta*d + (eta*c - f.y)*m); }
    return GlassFacet(m, f, alpha, inside);
}

// The incident masking term cancels the visible-normal sampling density.
// Exclude facets that send the chosen lobe below the wrong hemisphere.
fn ref_escape(alpha: f32, cosine: f32) -> f32 {
    if alpha == 0.0 { return 1.0; }
    if cosine <= 0.0 { return 0.0; }
    let a2 = alpha * alpha;
    return 2.0*cosine / (cosine + sqrt(a2 + (1.0-a2)*cosine*cosine));
}

// A sheet has a frosted front and a flat back. Parallel polished faces
// preserve the incoming direction exactly. A zero vector means TIR.
fn ref_sheet_exit(facet: GlassFacet, d: vec3<f32>, n: vec3<f32>, eta: f32) -> vec3<f32> {
    if facet.alpha == 0.0 { return d; }
    return refract(facet.inside,n,1.0/eta);
}

// Alpha is surface coverage, separate from optical transmission. Ignore
// other forward blends just as primary_hit does for the guide buffers.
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
            if g != 0u && (medium == g || hash2(pixel,seed+layer*137u).x < mask.x) { return h; }
        }
        distance = past_hit(h.t);
    }
    return Hit(RT_FAR, 0u, 0u, false, vec2<f32>(0.0));
}

#ifdef RAY_VOLUMES
var<private> flight_light:vec3<f32>;
#endif

fn ref_transport(start:vec3<f32>,dir:vec3<f32>,pixel:vec2<u32>,seed:u32,medium:u32)->TransportHit{
#ifdef RAY_VOLUMES
    flight_light=vec3<f32>(0.0);
#endif
    var leg=RayLeg(start,dir,vec3<f32>(1.0),0.0);
    for(var hop=0u;hop<=4u;hop++){
        let h=ref_hit(leg.start,leg.direction,pixel,seed,medium);
        let next=ray_opening(leg.start,leg.direction,h.t);
#ifdef RAY_VOLUMES
        let reach=select(h.t,next.distance,next.distance>0.0 && hop<4u);
        let fog=ray_medium(leg.start,leg.direction,reach,hash2(pixel,seed+977u*hop).x);
        flight_light+=leg.gain*fog.rgb;
        leg.gain*=fog.w;
#endif
        if next.distance==0.0 || hop==4u{return TransportHit(leg,h);}
        leg=RayLeg(next.start,next.direction,leg.gain*next.gain,leg.distance+next.distance);
    }
    return TransportHit(leg,Hit(RT_FAR,0u,0u,false,vec2<f32>(0.0)));
}

// A coated entrance reflects different fractions of each channel.
// Select one event for all three and compensate it by the RGB weight.
fn coated_glass(header:u32,eta:f32,cosine:f32,bare:f32,nm:f32)->vec3<f32>{
    let film=ray_film(header);
    if film.x<=0.0 || film.z<=0.0 || bare>=1.0 {return vec3<f32>(bare);}
    let r=(1.0-eta)/(1.0+eta);
    return mix(vec3<f32>(bare),film_fresnel_at(clamp(cosine,0.0,1.0),vec3<f32>(r*r),film,nm),film.x);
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

fn ref_light_visibility(o: vec3<f32>, d: vec3<f32>, reach: f32, nm: f32, basis: vec3<f32>, pairs: RefPairs, light: u32) -> vec3<f32> {
    let channels = shadow_mask(light);
    if (rt_coverage[0] & 1u) == 0u && frame.openings[0].tint.w==0.0 { return vec3<f32>(visibility(o,d,reach,false,channels)); }
    var start=o;
    var direction=d;
    var hops=0u;
    var distance = 0.0;
    var transmittance = vec3<f32>(1.0);
    var entry = 0.0;
    for (var layer = 0u; layer < 24u && distance < reach; layer++) {
        let h=raw_trace(start,direction,reach-distance,false);
        if frame.openings[0].tint.w!=0.0 {
            let leg=ray_opening(start,direction,min(h.t,reach-distance));
            if leg.distance>0.0 && leg.distance<reach-distance {
                if hops>=4u {return vec3<f32>(0.0);}
                hops++;
                transmittance*=ref_spectrum(leg.gain,basis);
                distance+=leg.distance+0.001;
                start=leg.start;
                direction=leg.direction;
                continue;
            }
        }
        if !h.hit { break; }
        if ref_shadowless(h) || excluded_blocker(h,channels) {
            start+=direction*past_hit(h.t);
            distance+=past_hit(h.t);
            continue;
        }
        let mask = hit_coverage(h);
        let g = ref_glass(h);
        var filter_rgb = vec3<f32>(0.0);
        if g != 0u && mask.x > 0.0 && !ref_mapped(pairs,light,h.inst) {
            let ior = ref_ior(g,nm);
            let thickness = ref_value(g+2u);
            let sheet = thickness >= 0.0;
            let cosine = clamp(-dot(hit_normal(h),direction),-1.0,1.0);
            let entering = cosine >= 0.0 || sheet;
            // Straight light connections give the exterior direction at
            // both faces. Evaluate the exit in reverse by reciprocity.
            // Using this angle inside the glass would cause false TIR.
            let f = ref_fresnel(abs(cosine),1.0/ior,sheet);
            filter_rgb = vec3<f32>(1.0-f.x);
            if entering {
                let tint = rt_instances[h.inst].albedo.rgb * surface_color(h).rgb * ray_map(h,7u,1u);
                filter_rgb *= ref_spectrum(tint,basis) * ref_curve(g-12u,0u,nm,1.0) * ref_transmission(g,ray_map(h,9u,2u));
                if !sheet { entry = distance+h.t; }
            }
            if sheet || !entering {
                let path = select(max(0.0,distance+h.t-entry),thickness/max(f.y,0.00001),sheet);
                filter_rgb *= ref_absorption(g,path,basis,nm);
            }
        }
        transmittance *= mix(vec3<f32>(1.0), filter_rgb, mask.x);
        if all(transmittance < vec3<f32>(0.0001)) { break; }
        start+=direction*past_hit(h.t);
            distance+=past_hit(h.t);
    }
    return transmittance;
}
