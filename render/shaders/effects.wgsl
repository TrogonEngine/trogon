#include "frame.wgsl"
#include "temporal_pass.wgsl"
#include "fullscreen.wgsl"
#include "fidelity_motion.wgsl"

@vertex fn vs_main(@builtin(vertex_index) i:u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i,0.0);
}

// Weight the colour change by the actual signal. Keep a separate sample
// under the old footprint to retire a moving spark or extinguished flame.
fn previous_effect(pixel:vec2<f32>)->vec4<f32>{
    if any(pixel<vec2<f32>(0.0)) || any(pixel>=frame.viewport.xy) {return vec4<f32>(0.0);}
    return textureLoad(taa_previous,vec2<i32>(pixel),0);
}
fn effect_signal(raw:vec4<f32>)->f32{
    let s=raw.z/max(raw.a,0.0001);
    return select(s,-1.0-s,s<0.0);
}
@fragment fn fs_main(@builtin(position) pos:vec4<f32>) -> @location(0) vec4<f32> {
    let p=vec2<i32>(pos.xy);
#ifdef NATIVE_GUIDE
    var confidence=1.0;
    if textureDimensions(taa_previous).x>1u {confidence=textureLoad(taa_previous,p,0).w;}
    var spec=vec4<f32>(0.0);
    if textureDimensions(taa_scene).x>1u {spec=textureLoad(taa_scene,p,0);}
    return vec4<f32>(spec.xy*vec2<f32>(0.5,-0.5)*spec.w,spec.z,1.0-confidence);
#else
#ifdef NATIVE_MOTION
    if frame.temporal_weight<=0.0 {return vec4<f32>(0.0);}
    var guide=vec4<f32>(0.0);
    if textureDimensions(taa_previous).x>1u {guide=textureLoad(taa_previous,p,0);}
    let delta=mix(stable_motion(pos.xy,p),guide.xy,guide.z);
    return vec4<f32>(delta*vec2<f32>(0.5,-0.5),0.0,1.0);
#else
    let raw=textureLoad(taa_scene,p,0);
    let velocity=raw.xy/max(raw.a,0.0001);
    if frame.temporal_weight<=0.0 {return vec4<f32>(velocity,raw.a,1.0-raw.a);}
    let scale=frame.viewport.xy*vec2<f32>(0.5,-0.5);
    let pixel=pos.xy+(frame.temporal_jitter.zw-frame.temporal_jitter.xy)*scale;
    let lost=max(0.0,previous_effect(pixel).a-raw.a);
    let old=previous_effect(pixel+velocity*scale);
    let opacity=abs(raw.a-old.a);
    let light=abs(effect_signal(raw)-effect_signal(old))*raw.a;
    var changed=max(lost,opacity+light);
    if raw.z<0.0 {changed=max(changed,raw.a);}
    return vec4<f32>(velocity,raw.a,1.0-clamp(changed,0.0,1.0));
#endif
#endif
}
