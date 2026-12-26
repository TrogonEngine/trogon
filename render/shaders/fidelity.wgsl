// Convert reverse-Z and stable NDC velocity for native temporal scalers.
// Only FSR uses a perceptual result. The engine keeps display-linear history.
#include "frame.wgsl"
#include "surface_buffer.wgsl"
#include "temporal_pass.wgsl"
#include "fullscreen.wgsl"
#include "pq.wgsl"

@vertex fn vs_main(@builtin(vertex_index) i:u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i,0.0);
}

fn surface_z(p:vec2<i32>) -> f32 {
    if frame.motion_active!=0u {
        let tag=textureLoad(taa_motion,p,0).w;
        if tag>0.0 && tag<1.0 {return tag*tag;}
    }
    return textureLoad(taa_depth,p,0);
}

// taa_motion in the dedicated RR group holds the front material.
// Mix physical guides, never the nonlinear packed colour or oct normal.
fn rr_coverage(t:vec4<f32>)->f32 {
    if t.x==0.0 {return 0.0;}
    let x=surface_code(t.x);
    let y=surface_code(t.y);
    return f32((x&3u)|((x>>6u)&12u)|((y<<3u)&48u))/63.0;
}
fn rr_front(t:vec4<f32>)->SurfaceTexel {
    let x=(surface_code(t.x)&0x7cfcu)|257u;
    let y=(surface_code(t.y)&0x7ff9u)|2u;
    return surface_unpack(vec4<f32>(surface_half(x),surface_half(y),t.zw));
}
@fragment fn fs_main(@builtin(position) pos:vec4<f32>) -> @location(0) vec4<f32> {
    let p=vec2<i32>(pos.xy);
#ifdef RR_DIFFUSE
    let t=textureLoad(taa_motion,p,0);
    let front=rr_front(t);
    let material=surface_unpack(textureLoad(taa_scene,p,0));
    let back=select(vec4<f32>(0.0),vec4<f32>(material.albedo*(1.0-material.metal),1.0),material.valid);
    return mix(back,vec4<f32>(front.albedo*(1.0-front.metal),1.0),rr_coverage(t));
#else
#ifdef RR_SPECULAR
    let t=textureLoad(taa_motion,p,0);
    let front=rr_front(t);
    let material=surface_unpack(textureLoad(taa_scene,p,0));
    let f0=mix(vec3<f32>(0.04),material.albedo,material.metal);
    let back=select(vec4<f32>(0.0),vec4<f32>(f0,1.0),material.valid);
    return mix(back,vec4<f32>(mix(vec3<f32>(0.04),front.albedo,front.metal),1.0),rr_coverage(t));
#else
#ifdef RR_NORMAL
    let t=textureLoad(taa_motion,p,0);
    let front=rr_front(t);
    let material=surface_unpack(textureLoad(taa_scene,p,0));
    let back=select(vec4<f32>(0.0,0.0,0.0,1.0),vec4<f32>(material.normal,material.rough),material.valid);
    let m=mix(back,vec4<f32>(front.normal,front.rough),rr_coverage(t));
    if dot(m.xyz,m.xyz)<0.000001 {return vec4<f32>(0.0,0.0,0.0,m.w);}
    return vec4<f32>(normalize(m.xyz),m.w);
#else
#ifdef DEPTH
    // Standard finite perspective with far = near * 1e6.
    return vec4<f32>(clamp((1.0-surface_z(p))*1.000001,0.0,1.0),0.0,0.0,1.0);
#else
#ifdef MOTION
    if frame.temporal_weight<=0.0 {return vec4<f32>(0.0);}
    let now=pos.xy*frame.viewport.zw*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0)-frame.temporal_jitter.xy;
    let old=frame.temporal_clip*vec4<f32>(now,surface_z(p),1.0);
    var delta=vec2<f32>(0.0);
    if old.w>0.0 {delta=old.xy/old.w-now;}
    if frame.motion_active!=0u {
        let v=textureLoad(taa_motion,p,0);
        if v.w>0.0 {delta=v.xy;}
        if v.w<0.0 {delta=vec2<f32>(0.0);}
    }
    return vec4<f32>(delta*vec2<f32>(0.5,-0.5),0.0,1.0);
#else
    let c=clamp(textureLoad(taa_scene,p,0).rgb,vec3<f32>(0.0),vec3<f32>(1.0));
#ifdef MIDPOINT
    if frame.temporal_upscale==3u {
        if frame.display.y>0.0 {
            let absolute=c*frame.display.y;
            if frame.display.w>0.0 {return vec4<f32>(hdr10_pq(absolute),1.0);}
            return vec4<f32>(absolute,1.0);
        }
        let encoded=select(1.055*pow(c,vec3<f32>(1.0/2.4))-0.055,c*12.92,c<=vec3<f32>(0.0031308));
        return vec4<f32>(encoded,1.0);
    }
    if frame.display.y>0.0 {
        // The native provider transports perceptual RGB relative to the
        // peak. Restore absolute luminance only at the output boundary.
        let rgb=select(pow((c+0.055)/1.055,vec3<f32>(2.4)),c/12.92,c<=vec3<f32>(0.04045))*frame.display.y;
        if frame.display.w>0.0{return vec4<f32>(hdr10_pq(rgb),1.0);}
        return vec4<f32>(rgb,1.0);
    }
    return vec4<f32>(c,1.0);
#else
    let uv=reconstruction_uv(pos.xy*frame.output_size.zw);
    let q=min(vec2<i32>(uv*frame.viewport.xy),vec2<i32>(frame.viewport.xy)-vec2<i32>(1));
    if frame.temporal_upscale==3u {return vec4<f32>(c,sqrt(surface_z(q)));}
    let linear=select(pow((c+0.055)/1.055,vec3<f32>(2.4)),c/12.92,c<=vec3<f32>(0.04045));
    return vec4<f32>(linear,sqrt(surface_z(q)));
#endif
#endif
#endif
#endif
#endif
#endif
}
