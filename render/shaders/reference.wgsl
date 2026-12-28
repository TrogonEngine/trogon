// Offline GPU integrator. Traverse the scene prepared for the view, with
// the same alpha tests, hit textures, light records and shadowing.
#include "rt.wgsl"
#include "spectral.wgsl"
#include "reference_glass.wgsl"
#include "reference_lens.wgsl"
#include "reference_sources.wgsl"
#include "reference_caustics.wgsl"
#include "pupil.wgsl"
#include "path_bsdf.wgsl"

fn ref_write(start:u32,c:vec3<f32>){
    rt_out[start]=bitcast<u32>(c.x);
    rt_out[start+1u]=bitcast<u32>(c.y);
    rt_out[start+2u]=bitcast<u32>(c.z);
}
// One invocation owns the entire pixel, including its optional group
// sums. Accumulate signed spectral contributions before the final clamp.
fn ref_group(base:u32,slot:u32,value:vec3<f32>){
    let tag=rt_out[rt_out[10]+slot];
    if tag>0u {
        let start=base+3u*(tag-1u);
        let sum=vec3<f32>(bitcast<f32>(rt_out[start]),bitcast<f32>(rt_out[start+1u]),bitcast<f32>(rt_out[start+2u]));
        ref_write(start,sum+value);
    }
}

fn ref_scale_groups(base:u32,count:u32,scale:f32){
    for(var j=0u;j<count*3u;j++){
        rt_out[base+j]=bitcast<u32>(bitcast<f32>(rt_out[base+j])*scale);
    }
}

// The upper bits of the flags say where the area light table starts.
fn path_ltc(i:u32)->u32{return rt_out[(rt_out[7]>>5u)+i];}
fn ref_plane(uv:vec2<f32>)->vec3<f32>{
    let clip=vec4<f32>(uv*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0),1.0,1.0);
    let p=frame.inv_view_proj*clip;
    return p.xyz/p.w;
}
fn ref_diffuse(n:vec3<f32>,sample_uv:vec2<f32>)->vec3<f32>{
    let angle=6.2831853*sample_uv.x;
    let tangent=normalize(cross(n,select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(n.y)>0.95)));
    return sqrt(sample_uv.y)*(cos(angle)*tangent+sin(angle)*cross(n,tangent))+sqrt(1.0-sample_uv.y)*n;
}
@compute @workgroup_size(8,8)
fn cs_reference(@builtin(global_invocation_id) id:vec3<u32>){
    let width=rt_out[0];
    let height=rt_out[1];
    let samples=rt_out[2];
    let limit=rt_out[3];
    let spectral=(rt_out[7]&1u)!=0u;
    let thin_lens=(rt_out[7]&2u)!=0u;
    // Light as the real-time picture has it: raster units and GGX lobes.
    let scene=(rt_out[7]&4u)!=0u;
    let pixel=id.xy+vec2<u32>(0u,rt_out[4]);
    if (id.x>=width || id.y>=rt_out[5] || pixel.y>=height){return;}
    let grid=rt_out[8];
    var pairs=RefPairs(0u,0u,0u);
    if grid!=0u {pairs=RefPairs(grid+4u,rt_out[grid],2u);}
    let measure=(rt_out[7]&16u)!=0u;
    let tolerance=bitcast<f32>(rt_out[9]);
    let fields=select(31u,select(32u,43u,grid!=0u),measure);
    let group_count=rt_out[11];
    let primary_count=rt_out[12];
    let has_front=(rt_coverage[0]&1u)!=0u;
    let stride=fields+select(0u,10u,has_front)+group_count*3u+primary_count+select(0u,1u,tolerance>0.0);
    let at=15u+(id.y*width+id.x)*stride;
    let front_at=at+fields;
    if has_front {rt_out[front_at]=0u;}
    let layer_base=front_at+select(0u,10u,has_front);
    let primary_base=layer_base+3u*group_count;
    for(var j=0u;j<3u*group_count;j++){rt_out[layer_base+j]=0u;}
    let size=vec2<f32>(f32(width),f32(height));
    let point=ref_plane((vec2<f32>(pixel)+0.5)/size);
    let eye=trace_eye(point);
    let center=normalize(point-eye);
    let guide=transport_primary(eye,center);
    let first=guide.surface;
    var direct=vec3<f32>(0.0);
    var indirect=direct;
    var emissive=direct;
    var indices=0u;
    var sun=0.0;
    var layers=0u;
    var glass_pixel=false;
    var reflection=0u;
    var origin=guide.leg.start;
    for(var z=0u;z<24u;z++){
        let h=raw_trace(origin,guide.leg.direction,RT_FAR,false);
        if (!h.hit){break;}
        if hit_coverage(h).x>0.0 {
            if layers==0u {
                glass_pixel=ref_glass(h)!=0u;
                if has_front && glass_pixel {
                    let surface=origin+h.t*guide.leg.direction;
                    var normal=mapped_hit_normal(h);
                    if dot(normal,guide.leg.direction)>0.0 {normal=-normal;}
                    rt_out[front_at]=h.inst+1u;
                    ref_write(front_at+1u,surface);
                    ref_write(front_at+4u,normal);
                    rt_out[front_at+7u]=h.tri-rt_instances[h.inst].offsets.y;
                    rt_out[front_at+8u]=bitcast<u32>(h.uv.x);
                    rt_out[front_at+9u]=bitcast<u32>(h.uv.y);
                }
            }
            layers++;
        }
        origin+=guide.leg.direction*past_hit(h.t);
    }
    if (first.hit){
        let p=guide.leg.start+guide.leg.direction*first.t;
        var n=hit_normal(first);
        if(dot(n,guide.leg.direction)>0.0){n=-n;}
        let mat=rt_instances[first.inst];
        // Primitive index is relative to this pose, independent of BVH placement.
        rt_out[at+28u]=first.tri-mat.offsets.y;
        rt_out[at+29u]=bitcast<u32>(first.uv.x);
        rt_out[at+30u]=bitcast<u32>(first.uv.y);
        let projected=ray_paint(first,p,n);
        let base=projected.base;
        let rough=projected.rough;
        n=projected.normal;
        ref_write(at+9u,n);
        ref_write(at+12u,base);
        ref_write(at+15u,p);
        rt_out[at+18u]=bitcast<u32>(-(frame.view*vec4<f32>(p,1.0)).z);
        rt_out[at+19u]=first.inst+1u;
        rt_out[at+20u]=bitcast<u32>(rough);
        ref_write(at+24u,reflected_ambient(p,n));
        if(rough<0.5){
            let d=reflected_direction(center,n);
            let next=primary_hit(p+n*0.001,d,RT_FAR);
            reflection=select(1u,2u,next.hit);
            if(next.hit && ray_history_uv(p+n*0.001+d*next.t).z>0.0){reflection=3u;}
        }
    }else{
        for(var j=9u;j<=20u;j++){rt_out[at+j]=0u;}
        ref_write(at+24u,vec3<f32>(0.0));
    }
    // Estimate the variance of the indirect mean from complete spectra.
    // Individual wavelength responses can differ even for a white light.
    let batch=select(1u,16u,spectral);
    let cycles=samples/batch;
    // Split the first two glass interfaces within groups of 4–8 spectra
    // (or RGB paths). Keep at least two independent groups for variance.
    // The centre ray only selects a sampling strategy, never a path.
    let split=glass_pixel && cycles>=8u;
    let groups=select(cycles,max(2u,(cycles+7u)/8u),split);
    var previous=vec3<f32>(0.0);
    var scatter=0.0;
    var photon_variance=0.0;
    var mapped_flux=vec3<f32>(0.0);
    var guide_gain=0.0;
    if measure && grid!=0u { rt_out[at+36u]=0u; }
    // The pilot fixes the production budget once. Never truncate a
    // wavelength set or the correlated Fresnel groups on glass.
    let adaptive=tolerance>0.0 && !split && cycles>=12u;
    let pilot=min(16u,cycles/2u);
    var stop=samples;
    var normalization=f32(samples);
    var beauty_sum=vec3<f32>(0.0);
    var beauty_scatter=0.0;
    var pilot_paths=vec3<f32>(0.0);
    var pilot_noise=0.0;
    var start_cycle=0u;
    for(var s=0u;s<stop;s++){
        let seed=rt_out[6]+s*97u;
        var offset=hash2(pixel,seed);
        if (samples==1u || (rt_out[7]&8u)!=0u){offset=vec2<f32>(0.5);}
        let sample_point=ref_plane((vec2<f32>(pixel)+offset)/size);
        var o=trace_eye(sample_point);
        var d=normalize(sample_point-o);
        if thin_lens {
            // Keep the focal plane stationary as the ray origin moves
            // across the pupil. Centre-ray AOVs above remain unblurred.
            let aperture=hash2(pixel,seed+4531u);
            let angle=6.2831853*aperture.x;
            var axis=vec2<f32>(cos(angle),sin(angle));
            if frame.iris.w>0.0 {
                axis=pupil((vec2<f32>(pixel)+offset)/size*frame.viewport.xy,axis,angle);
            }
            let focus=frame.focus.x;
            let plane=eye+d*(focus/max(0.00001,-(frame.view*vec4<f32>(d,0.0)).z));
            let radius=2.0*frame.focus.y*focus/(frame.viewport.y*frame.proj[1].y);
            let local=axis*radius*sqrt(aperture.y);
            let camera=transpose(mat3x3<f32>(frame.view[0].xyz,frame.view[1].xyz,frame.view[2].xyz));
            o=eye+camera*vec3<f32>(local.x,-local.y,0.0);
            d=normalize(plane-o);
        }
        var beta=vec3<f32>(1.0);
        var basis=vec3<f32>(0.0);
        var nm=0.0;
        var band=0u;
        if spectral {
            // Rotate each pixel's strata independently of the bounce RNG.
            band=(s+rt_out[6]+pixel.x*7u+pixel.y*11u)%16u;
            // Stratify refraction inside each observer band. Sampling
            // only the centre leaves gaps in a dispersed narrow beam.
            let wavelength=400.0+20.0*f32(band);
            nm=mix(max(400.0,wavelength-10.0),min(700.0,wavelength+10.0),hash2(pixel,seed+30001u).x);
            basis=spectral_basis(band);
            beta=spectral_response(band);
        }
        var blocked=false;
        if rt_out[13]>0u {
            let aperture=hash2(pixel,seed+4531u);
            let angle=6.2831853*aperture.x;
            var axis=vec2<f32>(cos(angle),sin(angle));
            if frame.iris.w>0.0 {
                axis=pupil((vec2<f32>(pixel)+offset)/size*frame.viewport.xy,axis,angle);
            }
            let camera=mat3x3<f32>(frame.view[0].xyz,frame.view[1].xyz,frame.view[2].xyz);
            let ray=lens_ray(rt_out[13],camera*d,vec2<f32>(axis.x,-axis.y)*sqrt(aperture.y),nm);
            o=eye+transpose(camera)*ray.point;
            d=transpose(camera)*ray.direction;
            beta*=ray.gain;
            blocked=ray.gain<=0.0;
            if blocked && primary_count>0u {rt_out[primary_base+s]=0u;}
        }
        // Air plus at most one new medium per bounce (limit <= 12).
        var media:array<u32,13>;
        var depth=0u;
        let cycle=s/batch;
        var begin=cycle;
        var end=cycle+1u;
        var rank=0u;
        if split {
            let group=cycle*groups/cycles;
            begin=(group*cycles+groups-1u)/groups;
            end=((group+1u)*cycles+groups-1u)/groups;
            // Rotate the strata together. Each path can take either
            // branch even when coverage or Fresnel varies within a pixel.
            let shift=hash2(pixel,rt_out[6]+2645u+group*523u).x;
            rank=(cycle-begin+u32(shift*f32(end-begin)))%(end-begin);
        }
        var quota=end-begin;
        var specular_chain=true;
        var travelled=0.0;
        var gather_origin=false;
        var through_caster=0u;
        var chosen=0u;
        var regular=0.0;
        let table=rt_out[14];
        for(var bounce=0u;bounce<limit && !blocked;bounce++){
            let sample_id=seed+7u*bounce;
            let medium=media[depth];
            let flight=ref_transport(o,d,pixel,sample_id+1957u,medium);
            let h=flight.surface;
            if primary_count>0u && bounce==0u {rt_out[primary_base+s]=select(0u,h.inst+1u,h.hit);}
            let straight=flight.leg.distance==0.0;
            if chosen!=0u {
                if !straight || !h.hit || h.inst!=rt_out[chosen+1u] || h.tri!=rt_out[chosen+2u] {break;}
            }
            o=flight.leg.start;
            d=flight.leg.direction;
#ifdef RAY_VOLUMES
            if chosen==0u {indirect+=beta*ref_spectrum(flight_light,basis);}
#endif
            beta*=flight.leg.gain;
            travelled+=flight.leg.distance;
            if(!h.hit){
                if through_caster>0u && ref_mapped(pairs,0xfffffffcu,through_caster-1u) {break;}
                let sky=textureSampleLevel(rt_irradiance,rt_sampler,d,0,0.0).rgb;
                indirect+=beta*ref_spectrum(sky,basis)*frame.env.x;
                break;
            }
            let pos=o+d*h.t;
            travelled+=h.t;
            var n=hit_normal(h);
            let front=dot(n,d)<0.0;
            if !front {n=-n;}
            let m=rt_instances[h.inst];
            let paint=ray_paint(h,pos,n);
            n=paint.normal;
            let hit_rough=paint.rough;
            let metal=paint.metal;
            let reflectance=ref_curve(m.offsets.w,0u,nm,1.0);
            let base_color=paint.base;
            let albedo=ref_spectrum(base_color,basis)*reflectance;
            var glow=ref_spectrum(paint.glow,basis)*ref_curve(m.offsets.w,1u,nm,1.0);
            if through_caster>0u && ref_mapped(pairs,0xfffffffdu,through_caster-1u) {glow=vec3<f32>(0.0);}
            if chosen!=0u {indirect+=beta*glow;break;}
            if regular>0.0 && straight && any(glow!=vec3<f32>(0.0)) {
                let count=rt_out[table];
                let i=source_find(table+2u,count,h);
                if i<count {glow*=regular/(regular+source_pdf(table+2u,i,d,h.t));}
            }
            regular=0.0;
            let g=ref_glass(h);
            if gather_origin {
                through_caster=h.inst+1u;
                gather_origin=false;
            }
            let bias=max(0.00003,0.000002*h.t);
            if medium!=0u {beta*=ref_absorption(medium,h.t,basis,nm);}
            if g!=0u {
                let thickness=ref_value(g+2u);
                let sheet=thickness>=0.0;
                let entering=front || sheet;
                // Share dielectric event samples across a wavelength set.
                // This avoids coloured speckle on neutral reflections.
                var event=hash2(pixel,rt_out[6]+cycle*97u+7u*bounce+4u);
                if bounce==0u && !split && !adaptive {
                    let shift=hash2(pixel,rt_out[6]+2645u).x;
                    event.y=fract((f32(cycle)+event.y)/f32(cycles)+shift);
                }
                if !entering || event.x<ref_transmission(g,ray_map(h,9u,2u)) {
                    var incident=ref_ior(medium,nm);
                    var target_ior=ref_ior(g,nm);
                    if !entering {
                        if depth==0u {
                            // The camera can start inside a closed volume.
                            incident=target_ior;
                            beta*=ref_absorption(g,h.t,basis,nm);
                        }
                        target_ior=ref_ior(media[max(1u,depth)-1u],nm);
                    }
                    let eta=incident/target_ior;
                    let facet = ref_facet(n, d, eta, sheet, hit_rough, hash2(pixel,rt_out[6]+cycle*97u+7u*bounce+14393u));
                    var f = facet.fresnel;
                    var reflected_rgb=vec3<f32>(f.x);
                    if entering && (rt_coverage[m.offsets.w+6u]&0x00800000u)!=0u {
                        reflected_rgb=coated_glass(m.offsets.w,eta,-dot(d,facet.normal),f.x,nm);
                        f.x=dot(reflected_rgb,vec3<f32>(0.33333333));
                    }
                    if bounce==0u {emissive+=beta*glow;} else {indirect+=beta*glow;}
                    // Reserve samples for both lobes, then compensate
                    // for the actual selection probability. The exit
                    // interface subdivides only the ranks that reached it.
                    var reflect_ray=event.y<f.x;
                    if bounce<2u && quota>1u && f.x>0.0 && f.x<1.0 {
                        let reflected=clamp(u32(f32(quota)*f.x+0.5),1u,quota-1u);
                        reflect_ray=rank<reflected;
                        let chosen=select(quota-reflected,reflected,reflect_ray);
                        beta*=select(1.0-f.x,f.x,reflect_ray)*f32(quota)/f32(chosen);
                        quota=chosen;
                        if !reflect_ray {rank-=reflected;}
                    }
                    if reflect_ray {
                        beta*=reflected_rgb/max(1e-10,f.x);
                        d = reflected_direction(d, facet.normal);
                        let escape = ref_escape(facet.alpha, dot(n, d));
                        if escape == 0.0 { break; }
                        beta *= escape;
                        o=pos+n*bias;
                    } else {
                        beta*=(vec3<f32>(1.0)-reflected_rgb)/max(1e-10,1.0-f.x);
                        let transmitted = facet.inside;
                        let escape = ref_escape(facet.alpha, -dot(n, transmitted));
                        if escape == 0.0 { break; }
                        beta *= escape;
                        if entering {beta*=albedo;}
                        if sheet {
                            d = ref_sheet_exit(facet, d, n, eta);
                            if dot(d, d) < 0.5 { break; }
                            let exit_cos = select(f.y, -dot(n, facet.inside), facet.alpha > 0.0);
                            let path = thickness / max(exit_cos, 0.00001);
                            beta*=ref_absorption(g,path,basis,nm);
                            o=pos+transmitted*path-n*bias;
                        } else {
                            // Radiance transport across a refractive boundary.
                            beta*=eta*eta;
                            if entering {
                                depth++;
                                media[depth]=g;
                            } else if depth>0u {depth--;}
                            d=transmitted;
                            o=pos-n*bias;
                        }
                    }
                    continue;
                }
            }
            o=pos+n*max(0.0003,0.00002*h.t);
            if grid!=0u && metal<1.0 {
                // Paths through glass and polished mirrors repeatedly hit
                // the same map. Their shared shot noise is not independent
                // across camera samples. Stop at the first diffuse gather.
                let receiver=measure && specular_chain;
                let gathered=ref_gather(grid,h.inst,pos,n,band,batch,receiver);
                let diffuse=albedo*(1.0-metal)*select(0.318309886,0.96,scene);
                indirect+=beta*diffuse*gathered.flux;
                if receiver {
                    let gain=beta*diffuse;
                    mapped_flux+=gain*gathered.flux;
                    photon_variance+=dot(gain*gain,gathered.variance);
                    let strength=dot(gain,gain);
                    if strength>guide_gain {
                        guide_gain=strength;
                        rt_out[at+36u]=select(0u,h.inst+1u,bounce>0u);
                        if bounce>0u {
                            rt_out[at+37u]=bitcast<u32>(travelled);
                            ref_write(at+38u,pos);
                            rt_out[at+41u]=pack4x8unorm(vec4<f32>(n*0.5+0.5,1.0));
                            let color=base_color;
                            rt_out[at+42u]=pack4x8unorm(vec4<f32>(color,1.0));
                        }
                    }
                }
            }
            if metal<1.0 || hit_rough>0.35 {through_caster=0u;}
            specular_chain=specular_chain && metal>=1.0 && hit_rough<=0.35;
            let film=ray_film(m.offsets.w);
            let tint=base_color*reflectance;
            let coated=ray_f0(mix(vec3<f32>(0.04),tint,metal),-dot(n,d),film,nm);
            var probability=metal;
            var specular=albedo*metal;
            var matte=albedo*(1.0-metal);
            if film.x>0.0 && film.z>0.0 {
                specular=ref_spectrum(coated,basis);
                matte*=vec3<f32>(1.0)-specular;
                probability=max(metal,dot(specular,vec3<f32>(0.33333333)));
            }
            let gain_lambert=beta*matte*0.318309886;
            // One shared call for direct lighting keeps the portal and glass walk
            // at one call site on backends that inline all shader functions.
            let lobes=path_lobes(n,-d,tint*(1.0-metal),coated,clamp(hit_rough,0.045,1.0));
            var light=vec3<f32>(0.0);
            let count=select(frame.ray_light_count,arrayLength(&rt_lights),scene);
            // For finite lights also try the source seen through each
            // aperture. Sample its shape and cone in the exit's space.
            var routes=1u;
            for(var i=0u;i<16u;i++){
                if frame.openings[i].tint.w==0.0 {break;}
                routes++;
            }
            for(var link=0u;link<count*routes+2u;link++){
                var source=link;
                var route=0u;
                if link>=2u {
                    source=2u+(link-2u)/routes;
                    route=(link-2u)%routes;
                }
                var contribution=vec3<f32>(0.0);
                var start=o;
                var axis=vec3<f32>(0.0);
                var reach=0.0;
                var emitter=0xffffffffu-source;
                if source<2u {
                    let lunar=source==1u;
                    let channels=select(frame.light_extra.y,frame.light_extra.z,lunar);
                    if !hit_shares(channels) {continue;}
                    if scene {
                        if lunar {continue;}
                        let toward=path_sunward();
                        let day=path_reflect(lobes,toward,frame.sun_color.rgb);
                        let day_sum=lobes.diffuse*day.diffuse+day.specular;
                        if !any(day_sum>vec3<f32>(0.0)) {continue;}
                        contribution=ref_spectrum(day_sum,basis);
                        axis=cone_dir(toward,frame.soft.x*0.5,hash2(pixel,sample_id+1u));
                    } else {
                        let dir=select(-frame.sun_dir.xyz,-frame.moon_dir.xyz,lunar);
                        let strength=select(frame.sun_color.rgb,frame.moon_color.rgb,lunar);
                        if dot(n,dir)<=0.0 || (lunar && !any(strength>vec3<f32>(0.0))) {continue;}
                        axis=cone_dir(select(normalize(dir),dir,lunar),select(frame.soft.x,frame.moon_color.w,lunar)*0.5,hash2(pixel,sample_id+1u+3u*source));
                        contribution=ref_spectrum(strength,basis)*max(dot(n,axis),0.0);
                    }
                    if !lunar || (channels&256u)!=0u {reach=RT_FAR;}
                } else {
                    let k=source-2u;
                    emitter=k;
                    var local=vec3<f32>(0.0);
                    var sample_pos=pos;
                    var sample_start=start;
                    var sample_lobes=lobes;
                    if !scene {
                        start=pos+n*0.001;
                        sample_start=start;
                    }
                    if route>0u {
                        let transfer=frame.openings[route-1u].transfer;
                        sample_pos=(transfer*vec4<f32>(pos,1.0)).xyz;
                        sample_start=(transfer*vec4<f32>(start,1.0)).xyz;
                        sample_lobes.n=(transfer*vec4<f32>(n,0.0)).xyz;
                        sample_lobes.v=(transfer*vec4<f32>(-d,0.0)).xyz;
                    }
                    if scene {
                        if !hit_shares(shadow_mask(k)) {continue;}
                        let part=path_projected(k,sample_pos,sample_lobes);
                        local=lobes.diffuse*part.diffuse+part.specular;
                    } else {
                        local=local_target(k,sample_pos,sample_lobes.n,sample_lobes.v);
                    }
                    if !any(local>vec3<f32>(0.0)) {continue;}
                    contribution=ref_spectrum(local,basis);
                    let shadowed=rt_lights[k].color_shadow.w>=0.0;
                    if shadowed || routes>1u {
                        let uv=hash2(pixel,sample_id+401u+k*13u);
                        var point=rt_lights[k].position_range.xyz;
                        if scene {point=path_light_point(k,sample_start,uv);}
                        else if is_tube(rt_lights[k].direction_type.w) {point=tube_point(k,sample_start,uv);}
                        let extent=length(point-sample_start);
                        if extent>select(0.001,0.002,scene) {
                            let toward=(point-sample_start)/extent;
                            axis=toward;
                            if route>0u {
                                // The upper 3x3 is orthogonal, also for mirrors.
                                let mtx=frame.openings[route-1u].transfer;
                                axis=vec3<f32>(dot(toward,mtx[0].xyz),dot(toward,mtx[1].xyz),dot(toward,mtx[2].xyz));
                            }
                            if routes>1u {
                                let entry=ray_window(start,axis,extent-0.001);
                                if route==0u {
                                    if entry.index!=16u {continue;}
                                } else {
                                    if entry.index!=route-1u {continue;}
                                    let beyond=entry.distance+0.001;
                                    if ray_window(sample_start+toward*beyond,toward,extent-beyond).index!=16u {continue;}
                                    if !shadowed {contribution*=ref_spectrum(frame.openings[route-1u].tint.rgb,basis);}
                                }
                            }
                            if shadowed {reach=extent-0.001;}
                        } else if route>0u {continue;}
                    }
                }
                var open=vec3<f32>(1.0);
                if reach>0.0 {open=ref_light_visibility(start,axis,reach,nm,basis,pairs,emitter);}
                if source==0u {
                    open*=cloud_visibility(pos);
                    if !scene && bounce==0u {sun+=dot(open,vec3<f32>(0.33333333));}
                } else if source==1u {open*=moon_cloud_visibility(pos);}
                contribution*=open;
                light+=contribution;
                if group_count>0u {ref_group(layer_base,source,select(gain_lambert,beta,scene)*contribution);}
                if !scene && bounce==0u && source>=2u && source<34u && any(contribution>vec3<f32>(0.00001)) {indices|=1u<<(source-2u);}
            }
            if scene {
                if bounce==0u {direct+=beta*light;emissive+=beta*glow;}else{indirect+=beta*(light+glow);}
                gather_origin=grid!=0u && metal<1.0;
                let next=path_bounce(lobes,hash2(pixel,sample_id+3u).x,hash2(pixel,sample_id+2u));
                beta*=ref_spectrum(next.weight,basis);
                d=next.dir;
                if all(abs(beta)<vec3<f32>(0.0001)){break;}
                continue;
            }
            let lit=matte*light*0.318309886;
            if (bounce==0u){direct+=beta*lit;emissive+=beta*glow;}else{indirect+=beta*(lit+glow);}
            let rnd=hash2(pixel,sample_id+2u);
            if(hash2(pixel,sample_id+3u).x<probability){
                beta*=specular/max(probability,1e-10);
                let rough=hit_rough;
                d=cone_dir(reflected_direction(d,n),rough*rough,rnd);
                if(dot(n,d)<=0.0){break;}
            }else{
                beta*=matte/max(1.0-probability,1e-10);
                gather_origin=grid!=0u;
                d=ref_diffuse(n,rnd);
                if table!=0u && medium==0u && bounce+1u<limit {
                    let proposal=source_sample(table,o,n,d,hash2(pixel,sample_id+5189u),hash2(pixel,sample_id+8011u));
                    d=proposal.dir;
                    beta*=proposal.weight;
                    chosen=proposal.triangle;
                    regular=proposal.regular;
                }
            }
            if(all(abs(beta)<vec3<f32>(0.0001))){break;}
        }
        if measure && s+1u==end*batch {
            // Reflected and transmitted paths in a group are correlated.
            // Measure variation between group means, weighted by their
            // path counts. Exclude the shared photon map.
            let paths=indirect-mapped_flux-pilot_paths;
            if begin>start_cycle {
                let prior=f32((begin-start_cycle)*batch);
                let weight=f32((end-begin)*batch);
                let delta=(paths-previous)/weight-previous/prior;
                scatter+=dot(delta,delta)*weight*prior/(prior+weight);
            }
            previous=paths;
        }
        if adaptive && end<=pilot && s+1u==end*batch {
            let total=(direct+indirect+emissive)/f32(batch);
            if begin>0u {
                let delta=total-beauty_sum-beauty_sum/f32(begin);
                beauty_scatter+=dot(delta,delta)*f32(begin)/f32(end);
            }
            beauty_sum=total;
            if end==pilot {
                let mean=total/f32(pilot);
                let variance=beauty_scatter/f32(pilot-1u);
                let target2=max(0.000003,dot(mean,mean))*tolerance*tolerance;
                // Retain at least four independent observations, and
                // a quarter of the cap, even for a perfectly flat pilot.
                let minimum=max(4u,(cycles+3u)/4u);
                let need=ceil(variance/max(target2,1e-30));
                let count=u32(clamp(need,f32(minimum),f32(cycles-pilot)));
                if count<cycles-pilot {
                    stop=(pilot+count)*batch;
                    // Keep the pilot's fraction of the final estimate
                    // constant regardless of its measured brightness.
                    let scale=f32(count)/f32(cycles-pilot);
                    normalization=f32(samples)*scale;
                    ref_scale_groups(layer_base,group_count,scale);
                    direct*=scale;
                    indirect*=scale;
                    emissive*=scale;
                    sun*=scale;
                    mapped_flux*=scale;
                    photon_variance*=scale;
                    // Independent variances of the two weighted sums.
                    pilot_paths=indirect-mapped_flux;
                    pilot_noise=scatter*f32(pilot*batch)/f32(pilot-1u)*scale*scale;
                    start_cycle=pilot;
                    previous=vec3<f32>(0.0);
                    scatter=0.0;
                }
            }
        }
    }
    if tolerance>0.0 {rt_out[primary_base+primary_count]=stop;}
    if measure {
        var path_noise=scatter/f32(samples*(groups-1u));
        if start_cycle>0u {
            let count=stop/batch-start_cycle;
            let production_noise=scatter*f32(count*batch)/f32(count-1u);
            path_noise=(pilot_noise+production_noise)/(normalization*normalization);
        }
        rt_out[at+31u]=bitcast<u32>(path_noise);
        if grid!=0u {
            // Average noise estimates within a band, then combine the
            // bands with squared weights.
            rt_out[at+32u]=bitcast<u32>(photon_variance/(normalization*f32(batch)));
            ref_write(at+33u,mapped_flux/normalization);
        }
    }
    if spectral {
        direct=max(direct,vec3<f32>(0.0));
        indirect=max(indirect,vec3<f32>(0.0));
        emissive=max(emissive,vec3<f32>(0.0));
    }
    let inv=1.0/normalization;
    ref_scale_groups(layer_base,group_count,inv);
    ref_write(at,direct*inv);
    ref_write(at+3u,indirect*inv);
    ref_write(at+6u,emissive*inv);
    rt_out[at+21u]=bitcast<u32>(sun*inv);
    rt_out[at+22u]=indices;
    rt_out[at+23u]=layers;
    rt_out[at+27u]=reflection;
}
