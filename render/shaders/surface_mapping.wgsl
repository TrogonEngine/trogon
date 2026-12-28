#include "surface_projection.wgsl"

// Blend four offset copies in a continuous lattice. Explicit derivatives
// keep mip selection independent of discontinuities in random offsets.
fn surface_random(tex: texture_2d<f32>, p: vec2<f32>) -> vec4<f32> {
    let i = floor(p);
    let f = smoothstep(vec2<f32>(0.0),vec2<f32>(1.0),fract(p));
    let x = dpdx(p);
    let y = dpdy(p);
    return mix(mix(textureSampleGrad(tex,material_sampler,p+surface_hash(i),x,y),
                   textureSampleGrad(tex,material_sampler,p+surface_hash(i+vec2<f32>(1,0)),x,y),f.x),
               mix(textureSampleGrad(tex,material_sampler,p+surface_hash(i+vec2<f32>(0,1)),x,y),
                   textureSampleGrad(tex,material_sampler,p+surface_hash(i+vec2<f32>(1,1)),x,y),f.x),f.y);
}

// A two-channel map has no Z. Rebuild it from the slope before a blend.
fn surface_normal_z(texel:vec4<f32>)->f32{
    let xy=texel.xy*2.0-1.0;
    return select(texel.z*2.0-1.0,sqrt(max(0.0,1.0-dot(xy,xy))),material.alpha.y>0.5);
}

fn surface_normal_axis(texel: vec4<f32>,axis:u32,normal:vec3<f32>,tangent:vec4<f32>)->vec4<f32>{
    let n=normalize(normal);
    let t=normalize(tangent.xyz-n*dot(n,tangent.xyz));
    let b=cross(n,t)*tangent.w;
    let xy=texel.xy*2.0-1.0;
    // Green points against V, and V follows the second axis of the plane.
    var d=vec3<f32>(xy.x,-xy.y,0.0);
    if axis==0u { d=d.zyx; }
    if axis==1u { d=d.xzy; }
    let v=normalize(vec3<f32>(dot(d,t),dot(d,b),max(0.1,surface_normal_z(texel))));
    return vec4<f32>(v*0.5+0.5,1.0);
}

fn surface_detail(a:vec4<f32>,b:vec4<f32>,amount:f32)->vec4<f32>{
    let xy=(a.xy-0.5)+(b.xy-0.5)*amount;
    let normal=normalize(vec3<f32>(xy*2.0,max(0.05,surface_normal_z(a))));
    return vec4<f32>(normal*0.5+0.5,a.a);
}

// Parallax occlusion mapping. Increase the sample count at grazing
// angles, then bisect the first crossing with the original gradients.
fn surface_parallax(p:LitOut, uv:vec2<f32>, height:f32)->vec2<f32>{
    let n=normalize(p.normal);
    let t=normalize(p.tangent.xyz-n*dot(p.tangent.xyz,n));
    let b=uv_bitangent(n,t,p.world,uv);
    let v=normalize(frame.camera_pos.xyz-p.world);
    let cosine=clamp(dot(v,n),0.0,1.0);
    let ray=vec2<f32>(dot(v,t),dot(v,b))*(-height)/max(0.18,cosine);
    let dx=dpdx(uv);
    let dy=dpdy(uv);
    let layers=i32(ceil(mix(32.0,8.0,cosine)));
    var lo=0.0;
    var hi=0.0;
    for(var i=0;i<=layers;i++){
        hi=f32(i)/f32(layers);
        if hi+textureSampleGrad(metal_rough_tex,material_sampler,uv+hi*ray,dx,dy).r>=1.0 {break;}
        lo=hi;
    }
    for(var j=0;j<4;j++){
        let mid=(lo+hi)*0.5;
        if mid+textureSampleGrad(metal_rough_tex,material_sampler,uv+mid*ray,dx,dy).r>=1.0 {
            hi=mid;
        } else {lo=mid;}
    }
    return ray*(lo+hi)*0.5;
}
