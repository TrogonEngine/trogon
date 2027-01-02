#ifdef LIQUID_VOLUMES
// March to the next brick face in empty space. In an occupied brick,
// choose a stride from its density, heat and emission variation. Clamp
// even a long constant-colour step to the next face so a narrow peak
// in the next brick cannot disappear between samples.
fn liquid_fire_stride(i:u32, c:vec3<f32>, d:vec3<f32>, fine:f32) -> f32 {
    let dims = plumes.items[i].bricks;
    let b = min(vec3<u32>(max(c+d*fine*0.0001,vec3<f32>(0.0))) / 8u,dims.xyz-vec3<u32>(1u));
    let slot = plume_pool[plumes.items[i].place.x+b.x+dims.x*(b.y+dims.y*b.z)];
    let edge = vec3<f32>(b*8u)+select(vec3<f32>(0.0),vec3<f32>(8.0),d>vec3<f32>(0.0));
    let delta = select(vec3<f32>(1e6),(edge-c)/select(d,vec3<f32>(1.0),abs(d)<vec3<f32>(1e-8)),abs(d)>=vec3<f32>(1e-8));
    let face = max(fine*0.0001,min(delta.x,min(delta.y,delta.z)));
    if slot == 0u {return face;}
    let variation = slot >> 24u;
    // The four or eight subpixel rays also stratify depth. Across the
    // footprint, keep at least two samples per cell at a steep front.
    let steps = select(select(4.0,2.0,variation>64u),8.0,variation<10u);
    return min(face, fine * steps);
}
#endif

#ifdef LIQUID_VOLUMES
#else
// Zero optical budget selects the ordinary deterministic segment
// integrator. A reference leg can instead end in a scattering event.
var<private> volume_tau: f32;
var<private> volume_event: vec4<f32>;
var<private> volume_g: f32;
var<private> volume_beams:u32;

// Trilinear beam irradiance and first directional moment. The optional
// atlas follows the reference photon buckets, one 32³ grid per medium.
fn volume_beam(i:u32,c:vec3<f32>,p:vec3<f32>,dir:vec3<f32>)->vec3<f32>{
    let q=clamp(c*(32.0/plumes.items[i].lattice.xyz)-0.5,vec3<f32>(0.0),vec3<f32>(31.0));
    let lo=min(vec3<u32>(q),vec3<u32>(30u));
    let f=q-vec3<f32>(lo);
    var energy=vec3<f32>(0.0);
    var moment=vec4<f32>(0.0);
    var weight=0.0;
    for(var k=0u;k<8u;k++){
        let corner=vec3<u32>(k,k>>1u,k>>2u)&vec3<u32>(1u);
        let v=lo+corner;
        let at=volume_beams+4u*(v.x+32u*(v.y+32u*(v.z+32u*i)));
        let b=unpack2x16float(rt_out[at+1u]);
        let e=vec3<f32>(unpack2x16float(rt_out[at]),b.x);
        let w=select(1.0-f,f,corner==vec3<u32>(1u));
        let a=w.x*w.y*w.z;
        let l=a*dot(abs(e),vec3<f32>(1.0));
        energy+=a*e;
        moment+=l*vec4<f32>(unpack2x16float(rt_out[at+2u]),unpack2x16float(rt_out[at+3u]).x,b.y);
        weight+=l;
    }
    if weight<=0.00000001 {return vec3<f32>(0.0);}
    moment/=weight;
    let strength=length(moment.xyz);
    if strength<0.001 {return max(energy,vec3<f32>(0.0));}
    let toward=moment.xyz/strength;
    let tau=plume_depth(p,toward,moment.w,8.0,0.5);
    let phase=plume_phase(plumes.items[i].albedo.w*min(1.0,strength),dot(toward,dir));
    return max(energy,vec3<f32>(0.0))*(phase*exp(-tau));
}
#endif

#ifdef REFERENCE_DEEP
// The light of the sun and the sky after more than one scattering event.
// The caller picks the first event with the probability that the segment
// loses light. From there the light walks on, volume by volume in proportion
// to extinction. Lamps and fire have their later events in the light grid.
fn plume_walk(start:vec3<f32>,incoming:vec3<f32>,ambient:vec3<f32>,seed:vec2<u32>)->vec3<f32>{
    var p=start;
    var d=incoming;
    var beta=vec3<f32>(1.0);
    var sum=vec3<f32>(0.0);
    for(var event=0u;event<plumes.events.x;event++){
        var sigma=0.0;
        var medium=0u;
        var share=0.0;
        for(var i=0u;i<plumes.count.x;i++){
            let c=plume_cells(i,p);
            if any(c<vec3<f32>(0.0)) || any(c>plumes.items[i].lattice.xyz) {continue;}
            let v=plume_at(i,c);
            if v.empty {continue;}
            let extinction=plume_extinction(i,v.value);
            sigma+=extinction;
            if extinction>0.0 && hash2(seed,event*53u+i).x*sigma<extinction {
                medium=i;
                share=plumes.items[i].range.x*v.value.x/extinction;
            }
        }
        beta*=plumes.items[medium].albedo.rgb*clamp(share,0.0,1.0);
        if all(beta<vec3<f32>(0.0001)) {break;}
        let g=plumes.items[medium].albedo.w;
        if event>0u {
            let lit=plume_lit(medium,plume_cells(medium,p));
            var source=ambient*lit.sky;
            if plumes.sun.w>0.0 && lit.sun>0.0 {
                source+=0.25*lit.sun*plume_phase(g,dot(d,plumes.sun.xyz))*frame.sun_color.rgb*visibility(p,plumes.sun.xyz,sun_reach(),false,frame.light_extra.y & 255u);
            }
            sum+=beta*source;
            if event+1u==plumes.events.x {break;}
        }
        d=ref_phase_direction(d,g,hash2(seed,1000u+event));
        var end=0.0;
        for(var i=0u;i<plumes.count.x;i++){
            let span=plume_span(i,p,d);
            if span.y>max(span.x,0.0) {end=max(end,span.y);}
        }
        if end<=0.0 {break;}
        end=primary_hit(p,d,end).t;
        let u=hash2(seed,2000u+event);
        var depth=-log(max(1e-6,1.0-u.x));
        let step=end/32.0;
        var found=false;
        for(var j=0u;j<32u;j++){
            let q=p+d*((f32(j)+u.y)*step);
            var extinction=0.0;
            for(var i=0u;i<plumes.count.x;i++){
                let c=plume_cells(i,q);
                if any(c<vec3<f32>(0.0)) || any(c>plumes.items[i].lattice.xyz) {continue;}
                let v=plume_at(i,c);
                if !v.empty {extinction+=plume_extinction(i,v.value);}
            }
            if extinction*step>=depth {
                p+=d*(f32(j)*step+depth/extinction);
                found=true;
                break;
            }
            depth-=extinction*step;
        }
        if !found {break;}
    }
    return sum;
}
#endif

// Integrate the source and extinction together between box boundaries.
// Empty stretches do not consume steps. Concurrent volumes share one
// transmittance so submission order does not affect the result.
fn ray_medium(origin:vec3<f32>,dir:vec3<f32>,reach:f32,jitter:f32)->vec4<f32>{
#ifdef LIQUID_SINGLE
    // A single plume cannot overlap another interval. Avoid allocating a
    // private span array per ray, particularly on diverging water pixels.
    let span=plume_span(0u,origin,dir);
    let t=max(0.0,span.x);
    let end=min(reach,span.y);
    let volume_count=1u;
#else
    let volume_count=plumes.count.x;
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
#endif
    var color=vec3<f32>(0.0);
    var thru=1.0;
    if end<=t {return vec4<f32>(color,thru);}
#ifdef LIQUID_VOLUMES
    let ambient=textureSampleLevel(env_irradiance,clamp_sampler,vec3<f32>(0.0,1.0,0.0),0,0.0).rgb*frame.env.x;
#else
    let ambient=textureSampleLevel(rt_irradiance,rt_sampler,vec3<f32>(0.0,1.0,0.0),0,0.0).rgb*frame.env.x;
#endif
    let facing=dot(dir,plumes.sun.xyz);
#ifdef REFERENCE_DEEP
    let walk_seed=bitcast<vec2<u32>>(dir.xy)^vec2<u32>(bitcast<u32>(jitter),bitcast<u32>(origin.z));
    let survival=hash2(walk_seed,3000u).x;
#endif
#ifdef LIQUID_SINGLE
        let boundary=end;
        let step_size=min(reach,plumes.items[0].lattice.w);
        let active_mask=1u;
        let active_index=0u;
        let limit=select(48.0,160.0,any(plumes.items[0].emission>vec4<f32>(0.0)));
#else
    for(var interval=0u;interval<32u && t<end && thru>0.001;interval++){
        var boundary=end;
        var step_size=reach;
        var active_mask=0u;
        var limit=48.0;
#ifdef LIQUID_VOLUMES
        var active_index=0u;
#endif
        for(var i=0u;i<plumes.count.x;i++){
            if spans[i].y<=t || spans[i].x>=spans[i].y {continue;}
            if spans[i].x>t {boundary=min(boundary,spans[i].x);continue;}
            boundary=min(boundary,spans[i].y);
            step_size=min(step_size,plumes.items[i].lattice.w);
            active_mask|=1u<<i;
#ifdef LIQUID_VOLUMES
            active_index=i;
            // Resolve thin emitting sheets at up to the primary march
            // density. Keep the ordinary budget for unlit smoke.
            if any(plumes.items[i].emission>vec4<f32>(0.0)) {limit=160.0;}
#endif
        }
#endif
        if active_mask!=0u{
#ifdef REFERENCE_DEEP
            let entering=vec4<f32>(color,-thru);
#endif
            let count=u32(clamp(ceil((boundary-t)/max(step_size,1e-6)),1.0,limit));
            let fine=(boundary-t)/f32(count);
            var last=count;
#ifdef LIQUID_VOLUMES
            let adaptive = liquid.look.w < 0.0 && limit > 48.0 && (active_mask & (active_mask-1u)) == 0u && plumes.items[active_index].bricks.w == 0u;
            let start=plume_cells(active_index,origin);
            let direction=plume_turned(active_index,dir);
            var cursor=t;
            if adaptive {last=160u;}
#endif
            for(var j=0u;j<last && thru>0.001;j++){
                var dt=fine;
                var sample_at=t+(f32(j)+jitter)*dt;
#ifdef LIQUID_VOLUMES
                if adaptive {
                    if cursor>=boundary {break;}
                    let step = liquid_fire_stride(active_index,start+direction*cursor,direction,fine);
                    dt = min(boundary-cursor,step);
                    // Pathological grids can cross more brick faces than
                    // the budget. Finish such a span at uniform spacing.
                    if last-j<=32u {dt=(boundary-cursor)/f32(last-j);}
                    sample_at=cursor+jitter*dt;
                    cursor+=dt;
                }
#endif
                let p=origin+dir*sample_at;
                var extinction=0.0;
                var light=vec3<f32>(0.0);
                var solar=vec3<f32>(0.0);
#ifdef LIQUID_VOLUMES
#else
                var scattering=vec3<f32>(0.0);
                var phase_moment=0.0;
                var focused=vec3<f32>(0.0);
#endif
                for(var i=0u;i<volume_count;i++){
                    if (active_mask & (1u<<i))==0u {continue;}
                    let c=plume_cells(i,p);
                    let v=plume_at(i,c);
                    if v.empty {continue;}
                    extinction+=plume_extinction(i,v.value);
                    light+=plume_glow(i,v.value);
                    let scatter=plumes.items[i].range.x*v.value.x*plumes.items[i].albedo.rgb;
                    if !any(scatter>vec3<f32>(0.0)) {continue;}
#ifdef LIQUID_VOLUMES
#else
                    if volume_beams!=0u {focused+=scatter*volume_beam(i,c,p,dir);}
                    if volume_tau>0.0 {
                        scattering+=scatter;
                        phase_moment+=dot(scatter,vec3<f32>(1.0))*plumes.items[i].albedo.w;
                        continue;
                    }
#endif
#ifdef LIQUID_COARSE_LIGHT
                    let lit=plume_coarse(i,c);
#else
                    let lit=plume_lit(i,c);
#endif
                    light+=scatter*(ambient*lit.sky+lit.glow);
                    solar+=scatter*(0.25*lit.sun*plume_phase(plumes.items[i].albedo.w,facing));
                }
#ifdef LIQUID_VOLUMES
                if plumes.sun.w>0.0 && any(solar>vec3<f32>(0.0)){
                    light+=solar*frame.sun_color.rgb*liquid_sun(p,-(frame.view*vec4<f32>(p,1.0)).z);
                }
#else
                var collision=false;
                var at=p;
                if volume_tau<=0.0 {light+=focused;}
                if volume_tau>0.0 {
                    // Survival already accounts for transmission. Integrate
                    // emission up to the first collision, including clear
                    // glowing segments. Keep the budget across empty gaps.
                    let tau=extinction*dt;
                    if tau<volume_tau {
                        color+=dt*light;
                        volume_tau-=tau;
                        continue;
                    }
                    let step=volume_tau/max(extinction,1e-10);
                    color+=step*light;
                    let distance=t+f32(j)*dt+step;
                    volume_event=vec4<f32>(scattering/max(extinction,1e-10),distance);
                    volume_g=phase_moment/max(dot(scattering,vec3<f32>(1.0)),1e-10);
                    if all(scattering<=vec3<f32>(0.0)) {return vec4<f32>(color,1.0);}
                    at=origin+dir*distance;
                    light=focused/max(extinction,1e-10);
                    collision=true;
                }
                // One visibility site for the deterministic sun and
                // next-event sampling at a collision. Emissive volumes
                // and the sky enter through the sampled continuation.
                let last=select(0u,plumes.count.y,collision);
                for (var k=0u;k<=last;k++) {
                    var toward=plumes.sun.xyz;
                    var lamp=frame.sun_color.rgb;
                    var length_to=RT_FAR;
                    var shadow_to=0.0;
                    if k==0u {
                        if plumes.sun.w<=0.0 {continue;}
                        if !collision && all(solar<=vec3<f32>(0.0)) {continue;}
                        shadow_to=sun_reach();
                    } else {
                        let local=plumes.lamps[k-1u];
                        let delta=local.position.xyz-at;
                        length_to=length(delta);
                        shadow_to=length_to;
                        if length_to>=local.position.w || length_to<=1e-5 {continue;}
                        toward=delta/length_to;
                        let f=length_to/local.position.w;
                        var window=1.0-f*f*f*f;
                        if local.direction.w>=-1.0 {
                            window*=clamp((dot(-toward,local.direction.xyz)-local.direction.w)*local.color.w,0.0,1.0);
                        }
                        lamp=local.color.rgb*(window*window/max(0.04,length_to*length_to));
                    }
                    var scale=solar;
                    if collision {
                        let shadow=plume_depth(at,toward,length_to,16.0,jitter);
                        scale=volume_event.rgb*(0.25*plume_phase(volume_g,dot(dir,toward))*exp(-shadow));
                    }
                    light+=scale*lamp*visibility(at,toward,shadow_to,false,frame.light_extra.y & 255u);
                }
                if collision {return vec4<f32>(color+light,1.0);}
#endif
                let transmitted=exp(-extinction*dt);
                color+=thru*light*select(dt,(1.0-transmitted)/max(extinction,1e-8),extinction*dt>1e-4);
#ifdef REFERENCE_DEEP
                if plumes.events.x>1u && volume_tau<=0.0 && thru>survival && thru*transmitted<=survival {
                    let depth=min(log(thru/max(survival,1e-6)),extinction*dt);
                    color+=plume_walk(origin+dir*(t+f32(j)*dt+depth/extinction),dir,ambient,walk_seed);
                }
#endif
                thru*=transmitted;
            }
#ifdef REFERENCE_DEEP
            deep_interval(origin,dir,t,boundary,vec4<f32>(color,-thru)-entering);
#endif
        }
#ifdef LIQUID_SINGLE
#else
        t=boundary;
    }
#endif
    return vec4<f32>(color,thru);
}
