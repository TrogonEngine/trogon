// Two ways to form x--y--lamp after a diffuse camera vertex x.
// The camera draws y with a cosine-weighted direction. A point lamp
// launches a uniform direction. Convert both densities to surface area
// at y using the triangle normal rather than the interpolated normal.
fn ref_balance(h: Hit, x: vec3<f32>, n: vec3<f32>, y: vec3<f32>, lamp: vec3<f32>, launch: bool) -> f32 {
    let m = rt_instances[h.inst];
    let a = h.tri * 3u;
    let ng = cross(blas_tris[a+1u].xyz - blas_tris[a].xyz, blas_tris[a+2u].xyz - blas_tris[a].xyz);
    let g = m.inv0.xyz * ng.x + m.inv1.xyz * ng.y + m.inv2.xyz * ng.z;
    let e = y - x;
    let l = y - lamp;
    let de = max(dot(e,e), 1e-12);
    let dl = max(dot(l,l), 1e-12);
    // Both contain 1/pi and the same normal normalization.
    let cosine = max(dot(n,e),0.0) * abs(dot(g,e)) / (de*de);
    var camera = cosine;
    // A mesh draw estimates emission alone. The regular camera density
    // includes the sky and the remaining quarter of cosine samples.
    let table = rt_out[14];
    if (table != 0u) {
        camera *= 0.25;
        let count = rt_out[table];
        let size = rt_out[table+1u];
        if (size > 0u) {
            let sky = source_sky_pdf(table+2u+3u*count, size, normalize(e));
            camera += select(0.75,0.375,count>0u)*sky*3.14159265*abs(dot(g,e))/(de*sqrt(de));
        }
    }
    let light = 0.25 * abs(dot(g,l)) / (dl * sqrt(dl));
    return select(camera,cosine,launch) / max(camera + light, 1e-30);
}

// Require unobstructed segments for the paired techniques. A path
// through transmission or an alpha hole keeps its ordinary estimator.
fn ref_segment(x: vec3<f32>, y: vec3<f32>) -> bool {
    let d = y - x;
    let r = length(d);
    return r > 0.002 && r < RT_FAR && !raw_trace(x, d/r, r-max(0.0001,r*0.00001), true).hit;
}

fn ref_connect(k: u32, x: vec3<f32>, n: vec3<f32>, u: vec2<f32>, nm: f32, basis: vec3<f32>) -> vec3<f32> {
    let lamp = rt_lights[k].position_range.xyz;
    let z = 2.0*u.x - 1.0;
    let phi = 6.2831853*u.y;
    let l = vec3<f32>(sqrt(max(0.0,1.0-z*z))*vec2<f32>(cos(phi),sin(phi)),z);
    let h = raw_trace(lamp, l, RT_FAR, false);
    if (!h.hit || h.t <= 0.002) { return vec3<f32>(0.0); }
    let y = lamp + h.t*l;
    let m = rt_instances[h.inst];
    if (dot(n,y-x) <= 0.0 || ref_glass(h) != 0u || ray_film(h).x > 0.0) { return vec3<f32>(0.0); }
    let mask = hit_coverage(h);
    if (mask.y < 0.0 || mask.x <= 0.0 || !ref_segment(x,y)) { return vec3<f32>(0.0); }
    let normal = hit_normal(h);
    let ny = select(normal,-normal,dot(normal,y-x)>0.0);
    let roughness = take_surface(m.albedo.w);
    let incident = local_target(k,y,ny,normalize(x-y));
    if (!any(incident>vec3<f32>(0.0))) { return vec3<f32>(0.0); }
    let maps=ray_maps(h,3u);
    let metal = clamp(m.emission.w*maps.mr.b, 0.0, 1.0);
    let color = m.albedo.rgb*surface_color(h).rgb*maps.base;
    let diffuse = ref_spectrum(color,basis)*ref_curve(m.offsets.w,0u,nm,1.0)*(1.0-metal);
    // Dividing by the light density and applying its balance weight
    // leaves the cosine density divided by the sum of both densities.
    return diffuse*ref_spectrum(incident,basis)*(0.318309886*ref_balance(h,x,n,y,lamp,true));
}
