// Two ways to form x--y--lamp after a diffuse camera vertex x.
// Both techniques condition on the same sampled light position. Panels
// launch cosine-weighted rays. Points, spots and tube axes launch
// uniformly on the sphere. Convert both densities to surface area
// at y using the triangle normal rather than the interpolated normal.
fn ref_balance(k: u32, h: Hit, x: vec3<f32>, n: vec3<f32>, y: vec3<f32>, lamp: vec3<f32>, launch: bool) -> f32 {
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
    let face = rt_lights[k].direction_type;
    var density = 0.25;
    if (face.w >= 1.5 && !is_tube(face.w)) {
        let c = dot(face.xyz,l)*inverseSqrt(dl);
        density = select(max(c,0.0),0.5*abs(c),(u32(face.w)&1u)!=0u);
    }
    let light = density * abs(dot(g,l)) / (dl * sqrt(dl));
    return select(camera,cosine,launch) / max(camera + light, 1e-30);
}

// Require unobstructed segments for the paired techniques. A path
// through transmission or an alpha hole keeps its ordinary estimator.
fn ref_segment(x: vec3<f32>, y: vec3<f32>) -> bool {
    let d = y - x;
    let r = length(d);
    return r > 0.002 && r < RT_FAR && !raw_trace(x, d/r, r-max(0.0001,r*0.00001), true).hit;
}

// The apparent strip and end cap of a tube depend on the receiver.
// Launch from the axis, then sample the visible outline separately at y.
// A panel can use its sampled position for both operations.
fn ref_launch_point(k:u32, x:vec3<f32>, uv:vec2<f32>)->vec3<f32> {
    let shape=rt_lights[k].direction_type;
    let center=rt_lights[k].position_range.xyz;
    if shape.w<1.5 {return center;}
    if is_tube(shape.w) {return center+(2.0*uv.x-1.0)*rt_lights[k].cone.xyz;}
    return path_light_point(k,x,uv);
}

fn ref_launch_dir(k:u32, u:vec2<f32>)->vec3<f32> {
    let face=rt_lights[k].direction_type;
    if face.w>=1.5 && !is_tube(face.w) {
        if (u32(face.w)&1u)==0u {return ref_diffuse(face.xyz,u);}
        let normal=select(face.xyz,-face.xyz,u.x>=0.5);
        return ref_diffuse(normal,vec2<f32>(fract(2.0*u.x),u.y));
    }
    let z=2.0*u.x-1.0;
    let phi=6.2831853*u.y;
    return vec3<f32>(sqrt(max(0.0,1.0-z*z))*vec2<f32>(cos(phi),sin(phi)),z);
}

// Do not downweight a camera path when either estimator would meet a
// transparent layer or cutout. Test all segments at one traversal site.
fn ref_clear(k:u32,x:vec3<f32>,y:vec3<f32>,lamp:vec3<f32>,shadow_point:vec3<f32>,launched:bool)->bool {
    let tube=is_tube(rt_lights[k].direction_type.w);
    for(var i=0u;i<3u;i++) {
        if i==1u && launched {continue;}
        if i==2u && !tube {break;}
        let start=select(select(x,lamp,i==1u),shadow_point,i==2u);
        if !ref_segment(start,y) {return false;}
    }
    return true;
}

fn ref_connect(k: u32, x: vec3<f32>, n: vec3<f32>, lamp: vec3<f32>, u: vec2<f32>, shadow_uv:vec2<f32>, nm: f32, basis: vec3<f32>) -> vec3<f32> {
    let l=ref_launch_dir(k,u);
    let h = raw_trace(lamp, l, RT_FAR, false);
    if (!h.hit || h.t <= 0.002) { return vec3<f32>(0.0); }
    let y = lamp + h.t*l;
    let m = rt_instances[h.inst];
    if (dot(n,y-x) <= 0.0 || ref_glass(h) != 0u || ray_film(h).x > 0.0) { return vec3<f32>(0.0); }
    let mask = hit_coverage(h);
    if (mask.y < 0.0 || mask.x <= 0.0) { return vec3<f32>(0.0); }
    let normal = hit_normal(h);
    let side = select(normal,-normal,dot(normal,y-x)>0.0);
    var shadow_point=lamp;
    if is_tube(rt_lights[k].direction_type.w) {shadow_point=tube_point(k,y+side*0.001,shadow_uv);}
    if !ref_clear(k,x,y,lamp,shadow_point,true) {return vec3<f32>(0.0);}
    let view=normalize(x-y);
    let paint = ray_paint(h,y,side,side,view,ray_maps(h,3u));
    let ny = paint.normal;
    let incident = local_target(k,y,ny,view);
    if (!any(incident>vec3<f32>(0.0))) { return vec3<f32>(0.0); }
    let diffuse = ref_spectrum(paint.base,basis)*ref_curve(m.offsets.w,0u,nm,1.0)*(1.0-paint.metal);
    // Dividing by the light density and applying its balance weight
    // leaves the cosine density divided by the sum of both densities.
    return diffuse*ref_spectrum(incident,basis)*(0.318309886*ref_balance(k,h,x,n,y,lamp,true));
}
