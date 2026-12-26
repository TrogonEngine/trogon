// Integrate the source and extinction together between box boundaries.
// Empty stretches do not consume steps. Concurrent volumes share one
// transmittance so submission order does not affect the result.
fn ray_medium(origin:vec3<f32>,dir:vec3<f32>,reach:f32,jitter:f32)->vec4<f32>{
    var spans:array<vec2<f32>,16>;
    var t=reach;
    var end=0.0;
    for(var i=0u;i<plumes.count.x;i++){
        let span=plume_span(i,origin,dir);
        spans[i]=vec2<f32>(max(0.0,span.x),min(reach,span.y));
        if spans[i].x<spans[i].y{
            t=min(t,spans[i].x);
            end=max(end,spans[i].y);
        }
    }
    var color=vec3<f32>(0.0);
    var thru=1.0;
    if end<=t {return vec4<f32>(color,thru);}
#ifdef LIQUID_VOLUMES
    let ambient=textureSampleLevel(env_irradiance,clamp_sampler,vec3<f32>(0.0,1.0,0.0),0,0.0).rgb*frame.env.x;
#else
    let ambient=textureSampleLevel(rt_irradiance,rt_sampler,vec3<f32>(0.0,1.0,0.0),0,0.0).rgb*frame.env.x;
#endif
    let facing=dot(dir,plumes.sun.xyz);
    for(var interval=0u;interval<32u && t<end && thru>0.001;interval++){
        var boundary=end;
        var step_size=reach;
        var active_mask=0u;
        var limit=48.0;
        for(var i=0u;i<plumes.count.x;i++){
            if spans[i].y<=t || spans[i].x>=spans[i].y {continue;}
            if spans[i].x>t {boundary=min(boundary,spans[i].x);continue;}
            boundary=min(boundary,spans[i].y);
            step_size=min(step_size,plumes.items[i].lattice.w);
            active_mask|=1u<<i;
#ifdef LIQUID_VOLUMES
            // Resolve thin emitting sheets at up to the primary march
            // density. Keep the ordinary budget for unlit smoke.
            if any(plumes.items[i].emission>vec4<f32>(0.0)) {limit=160.0;}
#endif
        }
        if active_mask!=0u{
            let count=u32(clamp(ceil((boundary-t)/max(step_size,1e-6)),1.0,limit));
            let dt=(boundary-t)/f32(count);
            for(var j=0u;j<count && thru>0.001;j++){
                let p=origin+dir*(t+(f32(j)+jitter)*dt);
                var extinction=0.0;
                var light=vec3<f32>(0.0);
                var solar=vec3<f32>(0.0);
                for(var i=0u;i<plumes.count.x;i++){
                    if (active_mask & (1u<<i))==0u {continue;}
                    let c=plume_cells(i,p);
                    let v=plume_at(i,c);
                    if v.empty {continue;}
                    extinction+=plume_extinction(i,v.value);
                    light+=plume_glow(i,v.value);
                    let scatter=plumes.items[i].range.x*v.value.x*plumes.items[i].albedo.rgb;
                    if !any(scatter>vec3<f32>(0.0)) {continue;}
                    let lit=plume_lit(i,c);
                    light+=scatter*(ambient*lit.sky+lit.glow);
                    solar+=scatter*(0.25*lit.sun*plume_phase(plumes.items[i].albedo.w,facing));
                }
                if plumes.sun.w>0.0 && any(solar>vec3<f32>(0.0)){
#ifdef LIQUID_VOLUMES
                    light+=solar*frame.sun_color.rgb*liquid_sun(p,-(frame.view*vec4<f32>(p,1.0)).z);
#else
                    light+=solar*frame.sun_color.rgb*visibility(p,plumes.sun.xyz,RT_FAR,false,frame.light_extra.y);
#endif
                }
                let transmitted=exp(-extinction*dt);
                color+=thru*light*select(dt,(1.0-transmitted)/max(extinction,1e-8),extinction*dt>1e-4);
                thru*=transmitted;
            }
        }
        t=boundary;
    }
    return vec4<f32>(color,thru);
}
