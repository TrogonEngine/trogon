// Convert reverse-Z and stable NDC velocity for native temporal scalers.
// Only FSR uses a perceptual result. Mode 4 preserves scene radiance.
#include "frame.wgsl"
#include "surface_buffer.wgsl"
#include "temporal_pass.wgsl"
#include "fullscreen.wgsl"
#include "display_rgb.wgsl"

@vertex fn vs_main(@builtin(vertex_index) i:u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i,0.0);
}

#include "fidelity_motion.wgsl"

// In the guide group taa_motion holds the nearest pane and
// taa_previous the next one, both from the current frame.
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
fn rr_over(t:vec4<f32>,back:vec4<f32>,channel:u32)->vec4<f32>{
    let cover=rr_coverage(t);
    if cover<=0.0 {return back;}
    let pane=rr_front(t);
    var value=vec4<f32>(pane.albedo*(1.0-pane.metal),1.0);
    if channel==1u {value=vec4<f32>(mix(vec3<f32>(0.04),pane.albedo,pane.metal),1.0);}
    if channel==2u {value=vec4<f32>(pane.normal,pane.rough);}
    return mix(back,value,cover);
}
fn rr_stack(p:vec2<i32>,back:vec4<f32>,channel:u32)->vec4<f32>{
    let middle=rr_over(textureLoad(taa_previous,p,0),back,channel);
    return rr_over(textureLoad(taa_motion,p,0),middle,channel);
}
@fragment fn fs_main(@builtin(position) pos:vec4<f32>) -> @location(0) vec4<f32> {
    let p=vec2<i32>(pos.xy);
#ifdef RR_DIFFUSE
    let material=surface_unpack(textureLoad(taa_scene,p,0));
    let back=select(vec4<f32>(0.0),vec4<f32>(material.albedo*(1.0-material.metal),1.0),material.valid);
    return rr_stack(p,back,0u);
#else
#ifdef RR_SPECULAR
    let material=surface_unpack(textureLoad(taa_scene,p,0));
    let f0=mix(vec3<f32>(0.04),material.albedo,material.metal);
    let back=select(vec4<f32>(0.0),vec4<f32>(f0,1.0),material.valid);
    return rr_stack(p,back,1u);
#else
#ifdef RR_NORMAL
    let material=surface_unpack(textureLoad(taa_scene,p,0));
    let back=select(vec4<f32>(0.0,0.0,0.0,1.0),vec4<f32>(material.normal,material.rough),material.valid);
    let m=rr_stack(p,back,2u);
    if dot(m.xyz,m.xyz)<0.000001 {return vec4<f32>(0.0,0.0,0.0,m.w);}
    return vec4<f32>(normalize(m.xyz),m.w);
#else
#ifdef DEPTH
    // Standard finite perspective with far = near * 1e6.
    return vec4<f32>(clamp((1.0-surface_z(p))*1.000001,0.0,1.0),0.0,0.0,1.0);
#else
#ifdef MOTION
    if frame.temporal_weight<=0.0 {return vec4<f32>(0.0);}
    let delta=stable_motion(pos.xy,p);
    return vec4<f32>(delta*vec2<f32>(0.5,-0.5),0.0,1.0);
#else
    let c=clamp(textureLoad(taa_scene,p,0).rgb,vec3<f32>(0.0),vec3<f32>(1.0));
#ifdef MIDPOINT
    if frame.temporal_upscale==3u {
        let shown=display_rgb(c);
        if frame.display.y>0.0 {
            let absolute=shown*frame.display.y;
            if frame.display.w>0.0 {return vec4<f32>(pq_rec2020(absolute),1.0);}
            return vec4<f32>(absolute,1.0);
        }
        let encoded=select(1.055*pow(shown,vec3<f32>(1.0/2.4))-0.055,shown*12.92,shown<=vec3<f32>(0.0031308));
        return vec4<f32>(encoded,1.0);
    }
    if frame.display.y>0.0 {
        // The native provider transports perceptual RGB relative to the
        // peak. Restore absolute luminance only at the output boundary.
        let rgb=display_rgb(select(pow((c+0.055)/1.055,vec3<f32>(2.4)),c/12.92,c<=vec3<f32>(0.04045)))*frame.display.y;
        if frame.display.w>0.0{return vec4<f32>(pq_rec2020(rgb),1.0);}
        return vec4<f32>(rgb,1.0);
    }
    if frame.working_space!=0u || frame.gamut_compression>0.0 {
        let shown=display_rgb(select(pow((c+0.055)/1.055,vec3<f32>(2.4)),c/12.92,c<=vec3<f32>(0.04045)));
        let encoded=select(1.055*pow(shown,vec3<f32>(1.0/2.4))-0.055,shown*12.92,shown<=vec3<f32>(0.0031308));
        return vec4<f32>(encoded,1.0);
    }
    return vec4<f32>(c,1.0);
#else
    let uv=reconstruction_uv(pos.xy*frame.output_size.zw);
    let q=min(vec2<i32>(uv*frame.viewport.xy),vec2<i32>(frame.viewport.xy)-vec2<i32>(1));
    if frame.temporal_upscale==4u {return vec4<f32>(textureLoad(taa_scene,p,0).rgb,sqrt(surface_z(q)));}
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
