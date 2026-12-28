// A cylinder scatters along cones about the fibre axis, irrespective of
// which way the triangles of a card face. Model surface reflection (R),
// through-transmission (TT) and a single internal reflection (TRT) with
// separate longitudinal widths and cuticle shifts.
fn strand_lobe(angle: f32, sigma: f32) -> f32 {
    let x = angle / sigma;
    return 0.39894228 * exp(-0.5*x*x) / sigma;
}

#ifdef DEEP_HAIR
// Independent forward deflections add longitudinal variance. As paths
// turn around the fibre, their azimuth tends toward the circular mean
// of (1-front)^2, which is 3/8.
fn hair_phase(order: f32, angle: f32, width: f32, front: f32) -> f32 {
    let variance = width*width + order*(0.08+width*width);
    let forward = (1.0-front)*(1.0-front);
    let azimuth = mix(0.375,forward,exp(-0.27*order));
    return strand_lobe(angle,sqrt(variance))*azimuth;
}

fn hair_scattered(pigment:vec3<f32>, angle:f32, width:f32, front:f32,
                  attenuation:vec3<f32>, body:vec3<f32>) -> vec3<f32> {
    // A Poisson count with optical depth tau, thinned by colour-dependent
    // absorption. Resolve the first three orders. Close the remaining
    // series at its conditional mean order, retaining its exact RGB energy.
    let tau = clamp(hair_tau,0.0,64.0);
    let mean = tau*hair_albedo(pigment);
    let straight = exp(-tau);
    let all_orders = exp(mean-vec3<f32>(tau));
    let one = straight*mean;
    let two = one*mean*0.5;
    let three = two*mean*(1.0/3.0);
    let bent = max(all_orders-vec3<f32>(straight),vec3<f32>(0.0));
    let rest = max(bent-one-two-three,vec3<f32>(0.0));
    let mass = dot(rest,vec3<f32>(1.0));
    let order = clamp(dot(mean,rest+three)/max(mass,1e-7),4.0,64.0);
    let glow = one*hair_phase(1.0,angle,width,front)
             + two*hair_phase(2.0,angle,width,front)
             + three*hair_phase(3.0,angle,width,front)
             + rest*hair_phase(order,angle,width,front);
    return attenuation*glow + body*bent;
}
#endif

fn strand_light(axis: vec3<f32>, v: vec3<f32>, l: vec3<f32>, radiance: vec3<f32>,
                pigment: vec3<f32>, f0: vec3<f32>, rough: f32) -> vec3<f32> {
    let sl = clamp(dot(l,axis),-1.0,1.0);
    let sv = clamp(dot(v,axis),-1.0,1.0);
    let cl = sqrt(max(0.0,1.0-sl*sl));
    let cv = sqrt(max(0.0,1.0-sv*sv));
    let azimuth = clamp((dot(v,l)-sl*sv)/max(1e-5,cl*cv),-1.0,1.0);
    let front = 0.5+0.5*azimuth;
    let h = 0.5*(asin(sl)+asin(sv));
    let width = max(0.055,rough*rough*0.75);
    let tilt = 0.035;
    let r = strand_lobe(h+2.0*tilt,width)*sqrt(front);
    let tt = strand_lobe(h-tilt,width*0.75)*pow(1.0-front,5.0);
    let trt = strand_lobe(h-4.0*tilt,width*1.8)*front;
    let half_cos = sqrt(clamp(0.5+0.5*dot(v,l),0.0,1.0));
    let fresnel = f_schlick(f0,half_cos);
    // The transmission path crosses both interfaces. At grazing views
    // along the axis the longer path attenuates more light.
    let entry = f_schlick(f0,cl);
    let exit = f_schlick(f0,cv);
    let path = 1.0/max(0.35,0.5*(cl+cv));
    let dye = clamp(pigment,vec3<f32>(0.0),vec3<f32>(1.0));
    let attenuation = pow(dye,vec3<f32>(0.5*path));
    let through = (1.0-entry)*(1.0-exit)*attenuation;
    let single = fresnel*r + through*(tt + entry*attenuation*trt);
    let multiple = dye*(0.18+0.32*front);
#ifdef DEEP_HAIR
    let scattered = hair_scattered(pigment,h-tilt,width,front,attenuation,multiple);
    return radiance*cl*((single+multiple)*exp(-hair_tau)+scattered);
#else
    return radiance * cl * (single + multiple);
#endif
}
