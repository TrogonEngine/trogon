// Sample one transport channel per RGB path. Stratify the channel across
// successive samples. Spectral paths already have a wavelength.
struct TissueExit {
    point: vec3<f32>,
    normal: vec3<f32>,
    weight: vec3<f32>,
};

fn skin_walk(h: Hit, pos: vec3<f32>, n: vec3<f32>, basis: vec3<f32>, pixel: vec2<u32>, seed: u32) -> TissueExit {
    let header = rt_instances[h.inst].offsets.w;
    var out = TissueExit(pos,n,vec3<f32>(1.0));
    if header==0u { return out; }
    let flags = rt_coverage[header+6u];
    if (flags & 0x00080000u)==0u { return out; }
    let at = ray_after_film(header,flags) + select(0u,6u,(flags & 0x00100000u)!=0u);
    let lengths = vec3<f32>(ref_value(at), ref_value(at+1u), ref_value(at+2u));
    let blood = ref_value(at+3u);
    let absorption = blood*vec3<f32>(36.0,360.0,220.0);
    var channel = basis;
    if !any(basis>vec3<f32>(0.0)) {
        let lane = (seed+pixel.x+2u*pixel.y)%3u;
        channel = select(vec3<f32>(0.0),vec3<f32>(1.0),vec3<u32>(lane)==vec3<u32>(0u,1u,2u));
        out.weight = 3.0*channel;
    }
    let path = dot(lengths,channel);
    if path<=0.0 {return out;}
    // The diffuse base already carries the analytic average for one
    // exponential flight. Replace it with Beer attenuation over this walk.
    let correction = 1.0+dot(absorption*lengths,channel);
    let rate = dot(absorption,channel);
    let eps = clamp(path*0.002,1e-6,0.00001);
    var p = pos - n*eps;
    var dir = ref_diffuse(-n,hash2(pixel,seed+1129u));
    var travelled = 0.0;
    for (var step=0u;step<48u;step++) {
        let draw = seed+20137u+1031u*step;
        let length_m = -log(max(1e-7,1.0-hash2(pixel,draw).x))*path;
        let exit = raw_trace(p,dir,length_m,false);
        if exit.hit {
            // Never continue through the gap to a neighbouring finger.
            if exit.inst!=h.inst {break;}
            out.point = p+dir*exit.t;
            out.normal = hit_normal(exit);
            if dot(out.normal,dir)<0.0 {out.normal = -out.normal;}
            out.weight *= correction*exp(-rate*(travelled+exit.t));
            return out;
        }
        travelled += length_m;
        p += dir*length_m;
        let uv = hash2(pixel,draw+1u);
        let z = 1.0-2.0*uv.x;
        let r = sqrt(max(0.0,1.0-z*z));
        let angle = 2.0*PI*uv.y;
        dir = vec3<f32>(r*cos(angle),r*sin(angle),z);
    }
    // An unfinished or open path contributes no transmitted light.
    out.weight = vec3<f32>(0.0);
    return out;
}
