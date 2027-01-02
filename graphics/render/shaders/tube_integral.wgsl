// Integrate both the facing strip and the visible end of a round
// emitter. X is diffuse irradiance, YZ are the two Fresnel weights.
fn tube_integral(t:TubeFacing,to:vec3<f32>,n:vec3<f32>,v:vec3<f32>,rough:f32)->vec3<f32> {
    let strip = area_shape(to, t.right, t.up, 2u, n, v);
    let fit = ltc_fit(rough, dot(n, v));
    let flat = mat3x3<f32>(vec3<f32>(1,0,0),vec3<f32>(0,1,0),vec3<f32>(0,0,1));
    var spec = area_form_factor(fit.minv, strip, true);
    var diff = area_form_factor(flat, strip, true);
    if (t.end_radius > 0.0) {
        let cap = tube_end(t,n,v);
        spec += area_form_factor(fit.minv, cap, true);
        diff += area_form_factor(flat, cap, true);
    }
    return vec3<f32>(min(diff,1.0),min(spec,1.0)*fit.lobe);
}
