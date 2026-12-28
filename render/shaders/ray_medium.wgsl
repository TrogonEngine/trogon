#ifndef LIQUID_VOLUMES
// Importance-sample the Henyey-Greenstein phase. The phase divided by
// its sampling density is one, leaving only the scattering albedo.
fn plume_direction(d:vec3<f32>,g:f32,u:vec2<f32>)->vec3<f32>{
    var mu=2.0*u.x-1.0;
    if abs(g)>0.001 {
        let a=(1.0-g*g)/(1.0-g+2.0*g*u.x);
        mu=clamp((1.0+g*g-a*a)/(2.0*g),-1.0,1.0);
    }
    let side=normalize(cross(d,select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(d.y)>0.9)));
    let phi=6.2831853*u.y;
    return d*mu+sqrt(max(0.0,1.0-mu*mu))*(side*cos(phi)+cross(d,side)*sin(phi));
}

// At an overlap choose the scattering volume in proportion to extinction.
// Sample free flight by accumulating the optical depth through all volumes.
fn plume_walk(start:vec3<f32>,incoming:vec3<f32>,jitter:f32,ambient:vec3<f32>)->vec3<f32>{
    var p=start;
    var d=incoming;
    var beta=vec3<f32>(1.0);
    var sum=vec3<f32>(0.0);
    let seed=bitcast<vec2<u32>>(start.xy)+vec2<u32>(bitcast<u32>(jitter),bitcast<u32>(start.z));
    for(var event=0u;event<plumes.count.w;event++){
        var sigma=0.0;
        var point=0u;
        var density=0.0;
        for(var i=0u;i<plumes.count.x;i++){
            let c=plume_cells(i,p);
            if any(c<vec3<f32>(0.0))||any(c>plumes.items[i].lattice.xyz){continue;}
            let v=plume_at(i,c);
            if v.empty {continue;}
            let e=plume_extinction(i,v.value);
            sigma+=e;
            if e>0.0 && hash2(seed,event*53u+i).x*sigma<e {
                point=i;
                density=plumes.items[i].range.x*v.value.x/e;
            }
        }
        if sigma<=0.0 || density<=0.0 {break;}
        let medium=plumes.items[point];
        beta*=medium.albedo.rgb*clamp(density,0.0,1.0);
        if all(beta<vec3<f32>(0.0001)){break;}
        if event>0u {
            let lit=plume_lit(point,plume_cells(point,p));
            var source=lit.glow+ambient*lit.sky;
            if plumes.sun.w>0.0 {
                let sun=lit.sun*plume_phase(medium.albedo.w,dot(d,plumes.sun.xyz));
                source+=0.25*sun*frame.sun_color.rgb*visibility(p,plumes.sun.xyz,RT_FAR,false,frame.light_extra.y);
            }
            sum+=beta*source;
        }
        if event+1u>=plumes.count.w {break;}
        d=plume_direction(d,medium.albedo.w,hash2(seed,1000u+event));
        let random=hash2(seed,2000u+event);
        var optical=-log(max(1e-6,1.0-random.x));
        var far=0.0;
        for(var i=0u;i<plumes.count.x;i++){
            let span=plume_span(i,p,d);
            if span.y>max(span.x,0.0){far=max(far,span.y);}
        }
        if far<=0.0 {break;}
        let wall=raw_trace(p,d,far,false);
        if wall.hit {far=wall.t;}
        let stride=far/32.0;
        var arrived=false;
        for(var j=0u;j<32u;j++){
            let q=p+d*((f32(j)+random.y)*stride);
            var loss=0.0;
            for(var i=0u;i<plumes.count.x;i++){
                let c=plume_cells(i,q);
                if any(c<vec3<f32>(0.0))||any(c>plumes.items[i].lattice.xyz){continue;}
                loss+=plume_extinction(i,plume_at(i,c).value);
            }
            optical-=loss*stride;
            if optical<=0.0 {p=q;arrived=true;break;}
        }
        if !arrived {break;}
    }
    return sum;
}
#endif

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
#ifndef LIQUID_VOLUMES
    // Draw one primary collision with probability equal to the loss of
    // transmittance. The deterministic march still integrates order one.
    let threshold=fract(131.71*jitter+0.37);
    var collision=vec3<f32>(0.0);
    var multiple=false;
#endif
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
#ifndef LIQUID_VOLUMES
                if plumes.count.w>1u && thru>=threshold && thru*transmitted<threshold {
                    collision=p;
                    multiple=true;
                }
#endif
                thru*=transmitted;
            }
        }
        t=boundary;
    }
#ifndef LIQUID_VOLUMES
    if multiple {color+=plume_walk(collision,dir,jitter,ambient);}
#endif
    return vec4<f32>(color,thru);
}
