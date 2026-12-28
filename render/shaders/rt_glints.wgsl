// The graph compiler supplies literals in raster shaders. A ray can hit
// any material, so these are private to the invocation, set for each hit.
var<private> GLINT_DENSITY: f32;
var<private> GLINT_SIZE: f32;
var<private> GLINT_SPREAD: f32;
var<private> GLINT_COLOUR: f32;
#include "ggx.wgsl"
#include "glints.wgsl"

fn has_ray_glints(hit: Hit) -> bool {
    let header = rt_instances[hit.inst].offsets.w;
    return header != 0u && (rt_coverage[header+6u] & 0x00100000u) != 0u;
}

fn flake_plane(p: vec3<f32>, axis: vec3<f32>) -> vec2<f32> {
    return select(select(p.xy,p.xz,axis.y>axis.z),p.zy,axis.x>max(axis.y,axis.z));
}

fn ray_after_film(header: u32, flags: u32) -> u32 {
    return header + select(12u,19u,(flags & 0x40000000u)!=0u) + 16u*countOneBits(ray_spectral_mask(flags))
        + select(0u,3u,(flags & 0x00800000u)!=0u) + select(0u,1u,(flags & 0x00400000u)!=0u);
}

fn ray_glints(hit: Hit, p: vec3<f32>, rd: vec3<f32>, n: vec3<f32>, receiver: vec3<f32>) {
    let inst = rt_instances[hit.inst];
    let header = inst.offsets.w;
    let flags = rt_coverage[header+6u];
    let at = ray_after_film(header,flags);
    GLINT_DENSITY = bitcast<f32>(rt_coverage[at]);
    GLINT_SIZE = bitcast<f32>(rt_coverage[at+1u]);
    GLINT_SPREAD = bitcast<f32>(rt_coverage[at+2u]);
    GLINT_COLOUR = bitcast<f32>(rt_coverage[at+3u]);
    let scale = bitcast<f32>(rt_coverage[at+4u]);
    glints.amount = bitcast<f32>(rt_coverage[at+5u]);

    // One ray cell covers two pixels along each axis. Grow this cone over
    // both legs of a planar reflection and project it onto the hit triangle.
    let travel = distance(frame.camera_pos.xyz,receiver) + distance(p,receiver);
    let width = 4.0*abs(frame.inv_proj[1].y)*frame.viewport.w*select(travel,1.0,abs(frame.inv_proj[3].w)>0.5);
    let axis = select(vec3<f32>(0,1,0),vec3<f32>(1,0,0),abs(rd.y)>0.9);
    let x = normalize(cross(rd,axis));
    let y = cross(rd,x);
    let geom = hit_normal(hit);
    let slope = dot(rd,geom);
    let along = rd*select(-1.0,1.0,slope>=0.0)/max(0.02,abs(slope));
    let dx = width*(x-along*dot(x,geom));
    let dy = width*(y-along*dot(y,geom));
    var uv = flake_plane(p,abs(geom));
    var du = flake_plane(dx,abs(geom));
    var dv = flake_plane(dy,abs(geom));
    var tangent = vec3<f32>(0.0);
    let coords = rt_coverage[header+1u];
    if scale>0.0 && coords!=0u {
        let k = coords+(hit.tri-inst.offsets.y)*6u;
        let base = corner_uv(k);
        let a = corner_uv(k+2u)-base;
        let b = corner_uv(k+4u)-base;
        let i = hit.tri*3u;
        let e = blas_tris[i+1u].xyz-blas_tris[i].xyz;
        let f = blas_tris[i+2u].xyz-blas_tris[i].xyz;
        let area = cross(e,f);
        let det = a.x*b.y-a.y*b.x;
        if abs(det)>1e-6*length(a)*length(b) && dot(area,area)>0.0 {
            let dual = area/dot(area,area);
            let inv = mat3x3<f32>(inst.inv0.xyz,inst.inv1.xyz,inst.inv2.xyz);
            let u = inv*cross(f,dual);
            let v = inv*cross(dual,e);
            uv = base+a*hit.uv.x+b*hit.uv.y;
            du = a*dot(u,dx)+b*dot(v,dx);
            dv = a*dot(u,dy)+b*dot(v,dy);
            let dv_world = u*a.y+v*b.y;
            tangent = cross(dv_world,geom);
            tangent *= sign(dot(tangent,u*a.x+v*b.x));
        }
    }
    tangent -= n*dot(n,tangent);
    if dot(tangent,tangent)<1e-8 {
        tangent = cross(n,select(vec3<f32>(0,1,0),vec3<f32>(1,0,0),abs(n.y)>0.9));
    }
    let t = normalize(tangent);
    glints_setup(uv*abs(scale),du*abs(scale),dv*abs(scale),mat3x3<f32>(t,cross(n,t),n));
}

fn flake_specular(n: vec3<f32>, v: vec3<f32>, l: vec3<f32>, f0: vec3<f32>, rough: f32, angular: f32) -> vec3<f32> {
    if dot(n,l)<=0.0 || dot(l+v,l+v)<1e-6 {return vec3<f32>(0.0);}
    let h = normalize(v+l);
    let a = max(0.002,rough*rough);
    let d = d_ggx(clamp(dot(n,h),0.0,1.0),a);
    let flakes = glint_spread(h,d,0.25*angular*angular);
    return flakes*v_smith(max(dot(n,v),0.0),dot(n,l),a)*f_schlick(f0,clamp(dot(v,h),0.0,1.0))*PI;
}
