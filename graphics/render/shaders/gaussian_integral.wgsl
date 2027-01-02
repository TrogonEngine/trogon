// Standard normal CDF. Symmetry keeps both tails bounded on thin splats.
fn splat_cdf(x: f32) -> f32 {
    let t = 1.0 / (1.0 + 0.2316419*abs(x));
    let p = t*(0.31938153+t*(-0.35656378+t*(1.78147794+t*(-1.82125598+t*1.33027443))));
    let tail = 0.39894228*exp(-0.5*x*x)*p;
    return select(tail,1.0-tail,x>=0.0);
}

fn splat_mass(lo:f32, hi:f32) -> f32 {
    return clamp(splat_cdf(hi)-splat_cdf(lo),0.0,1.0);
}
