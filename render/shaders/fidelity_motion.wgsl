fn surface_z(p:vec2<i32>) -> f32 {
    if frame.motion_active!=0u {
        let tag=textureLoad(taa_motion,p,0).w;
        if tag>0.0 && tag<1.0 {return tag*tag;}
    }
    return textureLoad(taa_depth,p,0);
}

fn stable_motion(pixel:vec2<f32>,p:vec2<i32>)->vec2<f32>{
    let now=pixel*frame.viewport.zw*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0)-frame.temporal_jitter.xy;
    let old=frame.temporal_clip*vec4<f32>(now,surface_z(p),1.0);
    var delta=vec2<f32>(0.0);
    if old.w>0.0 {delta=old.xy/old.w-now;}
    if frame.motion_active!=0u {
        let v=textureLoad(taa_motion,p,0);
        if v.w>0.0 {delta=v.xy;}
        if v.w<0.0 {delta=vec2<f32>(0.0);}
    }
    return delta;
}
