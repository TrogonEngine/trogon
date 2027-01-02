#include "fog_patch.wgsl"

// Clip first, then sample inside each crossing. A distant or narrow
// patch must not disappear between samples of a long reflected ray.
fn fog_chord(v:FogVolume, origin:vec3<f32>, direction:vec3<f32>, reach:f32)->vec2<f32>{
    let p=(v.inverse*vec4<f32>(origin,1.0)).xyz;
    let d=(v.inverse*vec4<f32>(direction,0.0)).xyz;
    let inv=1.0/select(d,vec3<f32>(1e-12),abs(d)<vec3<f32>(1e-12));
    let a=(-0.5-p)*inv;
    let b=(0.5-p)*inv;
    let lo=min(a,b);
    let hi=max(a,b);
    var start=max(0.0,max(lo.x,max(lo.y,lo.z)));
    var end=min(reach,min(hi.x,min(hi.y,hi.z)));
    if end>start && v.size.w>0.5 {
        let scale=vec3<f32>(1.0,select(0.0,1.0,v.size.w<1.5),1.0);
        let s=d*scale;
        let r=p*scale;
        let aa=dot(s,s);
        let bb=dot(r,s);
        let cc=dot(r,r)-0.25;
        let det=bb*bb-aa*cc;
        if det<0.0 || (aa<1e-16 && cc>0.0) {return vec2<f32>(0.0);}
        if aa>=1e-16{
            let root=sqrt(det);
            start=max(start,(-bb-root)/aa);
            end=min(end,(-bb+root)/aa);
        }
    }
    return vec2<f32>(start,max(0.0,end-start));
}

// Sum optical depths over the segment, mixing coincident media by
// extinction. Return premultiplied in-scattering and the fraction blocked.
fn fog_on_ray(origin:vec3<f32>,direction:vec3<f32>,reach:f32)->vec4<f32>{
    var tau=vec4<f32>(0.0);
    for(var i=0u;i<u32(frame.reflected_air.w);i++){
        let v=frame.reflected_fog[i];
        let chord=fog_chord(v,origin,direction,reach);
        if chord.y<=0.0{continue;}
        var density=1.0;
        if any(v.look.xyz>vec3<f32>(0.0)){
            density=0.0;
            for(var k=0u;k<4u;k++){
                let x=chord.x+(f32(k)+0.5)*0.25*chord.y;
                density+=0.25*patch_density(v,origin+x*direction,0.25*chord.y);
            }
        }
        tau+=v.fog*(density*chord.y);
    }
    let alpha=1.0-exp(-tau.a);
    let g=frame.fog_ambient.w;
    let phase=(1.0-g*g)/pow(max(0.01,1.0+g*g+2.0*g*dot(direction,frame.sun_dir.xyz)),1.5);
    let irradiance=frame.reflected_air.rgb+0.25*phase*(frame.sun_color.rgb * direct_gain(frame.effect_masks.w, frame.light_extra.y));
    return vec4<f32>(tau.rgb*irradiance*(alpha/max(tau.a,1e-6)),alpha);
}
