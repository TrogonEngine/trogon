// Input is linear Rec.709 at 80 nits/unit, including the composited HUD.
// Convert primaries before applying the absolute ST 2084 transfer.
fn to_rec2020(c: vec3<f32>) -> vec3<f32> {
    return vec3<f32>(
        dot(c,vec3<f32>(0.627404,0.329283,0.043313)),
        dot(c,vec3<f32>(0.069097,0.919540,0.011363)),
        dot(c,vec3<f32>(0.016391,0.088013,0.895596)));
}

fn pq_rec2020(rgb:vec3<f32>)->vec3<f32>{
    let p = pow(clamp(rgb*0.008,vec3<f32>(0.0),vec3<f32>(1.0)),vec3<f32>(0.1593017578125));
    return pow((0.8359375+18.8515625*p)/(1.0+18.6875*p),vec3<f32>(78.84375));
}

fn hdr10_pq(c:vec3<f32>)->vec3<f32>{
    return pq_rec2020(to_rec2020(c));
}

// from_hdr10_pq undoes hdr10_pq.
fn from_hdr10_pq(c: vec3<f32>) -> vec3<f32> {
    let p = pow(clamp(c,vec3<f32>(0.0),vec3<f32>(1.0)),vec3<f32>(1.0/78.84375));
    let rgb = 125.0*pow(max(p-0.8359375,vec3<f32>(0.0))/(18.8515625-18.6875*p),vec3<f32>(1.0/0.1593017578125));
    return to_rec709(rgb);
}

fn to_rec709(rgb:vec3<f32>)->vec3<f32>{
    return vec3<f32>(
        dot(rgb,vec3<f32>(1.660491,-0.587641,-0.072850)),
        dot(rgb,vec3<f32>(-0.124550,1.132900,-0.008349)),
        dot(rgb,vec3<f32>(-0.018151,-0.100579,1.118730)));
}
