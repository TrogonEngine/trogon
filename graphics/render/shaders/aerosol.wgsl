// Integral of (1 - squared radius)^2 clipped to the ellipsoid.
// Use the nearest point on the ray to keep the chord stable at grazing angles.
fn aerosol_integral(u: f32, h: f32) -> f32 {
    return u * (h*h + u*u*(u*u*0.2 - h*(2.0/3.0)));
}

fn aerosol_column(field: vec4<f32>, inv: vec3<f32>, origin: vec3<f32>, dir: vec3<f32>, reach: f32) -> f32 {
    let x = (origin-field.xyz)*inv;
    let d = dir*inv;
    let scale = max(length(d), 1e-16);
    let n = d/scale;
    let along = dot(x,n);
    let nearest = x - n*along;
    let h = 1.0-dot(nearest,nearest);
    if h<=0.0 {return 0.0;}
    let edge = sqrt(h);
    let lo = max(-edge,along);
    let hi = min(edge,along+reach*scale);
    if lo>=hi {return 0.0;}
    return field.w*max(0.0,aerosol_integral(hi,h)-aerosol_integral(lo,h))/scale;
}
