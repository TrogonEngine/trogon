// Offline GPU integrator. Traverse the scene prepared for the view, with
// the same alpha tests, hit textures, light records and shadowing.
#include "rt.wgsl"
#include "spectral.wgsl"
#include "reference_deep.wgsl"
#include "reference_glass.wgsl"
#include "reference_lens.wgsl"
#include "reference_polarization.wgsl"
#include "reference_sources.wgsl"
#ifdef REFERENCE_CONNECT
#include "reference_connect.wgsl"
#endif
#include "reference_caustics.wgsl"
#include "pupil.wgsl"
#include "path_bsdf.wgsl"
#include "path_emitters.wgsl"
#include "portal_light.wgsl"

struct RefSequence {
    pixel:vec2<u32>,
    row:u32,
    scramble:u32,
};

// The CPU table stores the most significant digit in bit zero. Addition,
// odd multiplication and xor with an even multiple are permutations on
// every low-bit prefix. Thus each dyadic stratum remains occupied once.
fn ref_pair(q:RefSequence,dim:u32,seed:u32,stream:u32) -> vec2<f32> {
    let shift=hash2(q.pixel,select(seed,q.scramble+dim*1987u+stream*65537u,q.row!=0u));
    if q.row==0u {return shift;}
    let word=rt_out[q.row+dim];
    let key=vec2<u32>(shift*65536.0);
    var x=vec2<u32>(word & 65535u,word >> 16u);
    x=(x+key)*(key*2u+vec2<u32>(1u));
    x^=x*0x6c50u;
    x^=x*0xb82eu;
    x^=x*0x9a64u;
    // Reverse the low sixteen bits explicitly. The SPIR-V round trip
    // used for the other shader targets cannot read OpBitReverse.
    x=((x & vec2<u32>(0x5555u)) << vec2<u32>(1u)) | ((x >> vec2<u32>(1u)) & vec2<u32>(0x5555u));
    x=((x & vec2<u32>(0x3333u)) << vec2<u32>(2u)) | ((x >> vec2<u32>(2u)) & vec2<u32>(0x3333u));
    x=((x & vec2<u32>(0x0f0fu)) << vec2<u32>(4u)) | ((x >> vec2<u32>(4u)) & vec2<u32>(0x0f0fu));
    x=((x & vec2<u32>(255u)) << vec2<u32>(8u)) | (x >> vec2<u32>(8u));
    return vec2<f32>(x)/65536.0;
}

fn ref_write(start:u32,c:vec3<f32>){
    rt_out[start]=bitcast<u32>(c.x);
    rt_out[start+1u]=bitcast<u32>(c.y);
    rt_out[start+2u]=bitcast<u32>(c.z);
}
// One invocation owns the entire pixel, including its optional group
// sums. Accumulate signed spectral contributions.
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
// Where a pixel is for inv_view_proj, which contains the raster passes'
// temporal jitter. The rays and guides belong to the camera without it.
fn ref_ndc(uv:vec2<f32>)->vec2<f32>{
    return uv*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0)+frame.temporal_jitter.xy;
}
fn ref_origin(uv:vec2<f32>)->vec3<f32>{
    if frame.proj[3].w==0.0 {return frame.camera_pos.xyz;}
    // Unproject each sample onto view z=0. Subpixel sampling moves
    // the origin without changing the direction in an orthographic view.
    let p=frame.inv_view_proj*vec4<f32>(ref_ndc(uv),frame.proj[3].z,1.0);
    return p.xyz/p.w;
}
fn ref_direction(uv:vec2<f32>)->vec3<f32>{
    if frame.proj[3].w!=0.0 {
        return -normalize(vec3<f32>(frame.view[0].z,frame.view[1].z,frame.view[2].z));
    }
    if (rt_out[16]&1u)!=0u {
        let yaw=(uv.x-0.5)*6.283185307;
        let pitch=(0.5-uv.y)*3.141592654;
        let local=vec3<f32>(sin(yaw)*cos(pitch),sin(pitch),-cos(yaw)*cos(pitch));
        let camera=mat3x3<f32>(frame.view[0].xyz,frame.view[1].xyz,frame.view[2].xyz);
        return normalize(transpose(camera)*local);
    }
    let clip=vec4<f32>(ref_ndc(uv),1.0,1.0);
    let p=frame.inv_view_proj*clip;
    return normalize(p.xyz/p.w-frame.camera_pos.xyz);
}
fn ref_diffuse(n:vec3<f32>,sample_uv:vec2<f32>)->vec3<f32>{
    let angle=6.2831853*sample_uv.x;
    let tangent=normalize(cross(n,select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(n.y)>0.95)));
    return sqrt(sample_uv.y)*(cos(angle)*tangent+sin(angle)*cross(n,tangent))+sqrt(1.0-sample_uv.y)*n;
}
#ifdef REFERENCE_SKIN
#include "reference_skin.wgsl"
#endif
@compute @workgroup_size(8,8)
fn cs_reference(@builtin(global_invocation_id) id:vec3<u32>){
    let width=rt_out[0];
    let height=rt_out[1];
    var samples=rt_out[2];
    let limit=rt_out[3];
    let spectral=(rt_out[7]&1u)!=0u;
    let thin_lens=(rt_out[7]&2u)!=0u;
    // Light as the real-time picture has it: raster units and GGX lobes.
    let scene=(rt_out[7]&4u)!=0u;
    let visible_lamps=(rt_out[16]&8u)!=0u;
    let lamp_count=select(frame.ray_light_count,arrayLength(&rt_lights),scene);
    let pixel=id.xy+vec2<u32>(0u,rt_out[4]);
    if (id.x>=width || id.y>=rt_out[5] || pixel.y>=height){return;}
    let grid=rt_out[8];
#ifdef RAY_VOLUMES
    if grid!=0u && (rt_out[16]&4u)!=0u {
        // The final bucket boundary points at the volume beam atlas.
        volume_beams=grid+rt_out[grid+rt_out[grid+3u]+rt_out[grid+2u]+1u];
    }
#endif
    var pairs=RefPairs(0u,0u,0u);
    if grid!=0u {pairs=RefPairs(grid+4u,rt_out[grid],2u);}
    let measure=(rt_out[7]&16u)!=0u;
    let tolerance=bitcast<f32>(rt_out[9]);
    let separate=(rt_out[16]&128u)!=0u;
    let base_fields=select(31u,select(32u,54u,grid!=0u),measure);
    deep_limit=rt_out[16]>>16u;
    let deep_words=select(0u,1u+6u*deep_limit,deep_limit>0u);
    let lens_guide=(rt_out[16]&1024u)!=0u;
    let guide_words=select(0u,3u,lens_guide);
    let area_filter=(rt_out[16]&2048u)!=0u;
    let area_words=select(0u,4u,area_filter);
    let confidence=(rt_out[16]&4096u)!=0u;
    let error_words=select(0u,3u,confidence);
    let covariance=(rt_out[16]&8192u)!=0u;
    let covariance_words=select(0u,6u,covariance);
    let glass_guide=(rt_out[16]&16384u)!=0u;
    let glass_words=select(0u,10u,glass_guide);
    let fields=base_fields+guide_words+area_words+error_words+covariance_words+glass_words+deep_words+select(0u,15u,separate);
    let group_count=rt_out[11];
    let primary_count=rt_out[12];
    let weighted_mattes=(rt_out[16]&16u)!=0u;
    let matte_words=select(primary_count,primary_count*2u,weighted_mattes);
    let budgeted=(rt_out[16]&256u)!=0u;
    let probing=(rt_out[16]&512u)!=0u;
    let stride=fields+group_count*3u+matte_words+select(0u,1u,tolerance>0.0 || budgeted);
    let spectra=rt_out[17];
    let polarized=(rt_out[16]&32u)!=0u;
    let at=20u+(id.y*width+id.x)*stride;
    if budgeted && !probing {samples=rt_out[at];}
    let guide_base=at+base_fields;
    let area_base=guide_base+guide_words;
    let error_base=area_base+area_words;
    let covariance_base=error_base+error_words;
    let glass_base=covariance_base+covariance_words;
    if glass_guide {rt_out[glass_base]=0u;}
    deep_base=glass_base+glass_words;
    let layer_base=at+fields;
    let primary_base=layer_base+3u*group_count;
    for(var j=0u;j<3u*group_count;j++){rt_out[layer_base+j]=0u;}
    let size=vec2<f32>(f32(width),f32(height));
    let center=ref_direction((vec2<f32>(pixel)+0.5)/size);
    let eye=ref_origin((vec2<f32>(pixel)+0.5)/size);
    let guide=transport_primary(eye,center,vec2<f32>(0.0));
    let first=guide.surface;
    var front_lamp=LampHit(RT_FAR,0xffffffffu,vec3<f32>(0.0));
    if visible_lamps {
        front_lamp=path_lamp_hit(guide.leg.start,guide.leg.direction,select(RT_FAR,first.t,first.hit),lamp_count);
    }
    var direct=vec3<f32>(0.0);
    var indirect=direct;
    var emissive=direct;
    // Mesh hits (primary, secondary), sky, participating media, photon gathers.
    var passes:array<vec3<f32>,5>;
    var aperture_depth=vec3<f32>(0.0);
    var indices=0u;
    var sun=0.0;
    var layers=0u;
    var glass_pixel=false;
    var reflection=0u;
    var reflection_origin=vec3<f32>(0.0);
    var reflection_dir=vec3<f32>(0.0);
    if front_lamp.index!=0xffffffffu {
        let p=guide.leg.start+guide.leg.direction*front_lamp.t;
        let depth=select(-(frame.view*vec4<f32>(p,1.0)).z,length(p-eye),(rt_out[16]&1u)!=0u);
        for(var j=9u;j<=20u;j++){rt_out[at+j]=0u;}
        for(var j=24u;j<=30u;j++){rt_out[at+j]=0u;}
        ref_write(at+9u,front_lamp.n);
        ref_write(at+15u,p);
        rt_out[at+18u]=bitcast<u32>(depth);
        glass_pixel=false;
        layers=1u;
    }else if (first.hit){
        let p=guide.leg.start+guide.leg.direction*first.t;
        var n=hit_normal(first);
        if(dot(n,guide.leg.direction)>0.0){n=-n;}
        let mat=rt_instances[first.inst];
        // Primitive index is relative to this pose, independent of BVH placement.
        rt_out[at+28u]=first.tri-mat.offsets.y;
        rt_out[at+29u]=bitcast<u32>(first.uv.x);
        rt_out[at+30u]=bitcast<u32>(first.uv.y);
        let paint=ray_paint(first,p,n,n,-guide.leg.direction,ray_maps(first,3u));
        let base=paint.base;
        let rough=paint.rough;
        n=paint.normal;
        ref_write(at+9u,n);
        ref_write(at+12u,base);
        ref_write(at+15u,p);
        let depth_guide=select(-(frame.view*vec4<f32>(p,1.0)).z,length(p-eye),(rt_out[16]&1u)!=0u);
        rt_out[at+18u]=bitcast<u32>(depth_guide);
        rt_out[at+19u]=first.inst+1u;
        rt_out[at+20u]=bitcast<u32>(rough);
        ref_write(at+24u,reflected_ambient(p,n));
        if(rough<0.5){
            reflection_origin=p+n*0.001;
            reflection_dir=reflected_direction(center,n);
            reflection=1u;
        }
    }else{
        for(var j=9u;j<=20u;j++){rt_out[at+j]=0u;}
        for(var j=28u;j<=30u;j++){rt_out[at+j]=0u;}
        ref_write(at+24u,vec3<f32>(0.0));
    }
    // Share the coverage traversal between layer counting and the
    // reflection guide. DXIL inlines the entire neural alpha decoder.
    if front_lamp.index==0xffffffffu {
        for(var guide_ray=0u;guide_ray<=min(reflection,1u);guide_ray++){
            let start=select(guide.leg.start,reflection_origin,guide_ray!=0u);
            let dir=select(guide.leg.direction,reflection_dir,guide_ray!=0u);
            var origin=start;
            var distance=0.0;
            var pane=glass_guide;
            for(var z=0u;z<24u && distance<RT_FAR;z++){
                let h=raw_trace(origin,dir,RT_FAR-distance,false);
                if !h.hit {break;}
                let mask=hit_coverage(h);
                if guide_ray==0u {
                    if mask.x>0.0 {
                        let glass=ref_glass(h)!=0u;
                        if layers==0u {glass_pixel=glass;}
                        layers++;
                        // The nearest pane in front of the opaque guides.
                        if pane && glass && (!first.hit || distance+h.t<first.t) {
                            pane=false;
                            let normal=hit_normal(h);
                            rt_out[glass_base]=h.inst+1u;
                            ref_write(glass_base+1u,origin+dir*h.t);
                            ref_write(glass_base+4u,select(normal,-normal,dot(normal,dir)>0.0));
                            rt_out[glass_base+7u]=h.tri-rt_instances[h.inst].offsets.y;
                            rt_out[glass_base+8u]=bitcast<u32>(h.uv.x);
                            rt_out[glass_base+9u]=bitcast<u32>(h.uv.y);
                        }
                    }
                    let step=past_hit(h.t);
                    distance+=step;
                    origin+=dir*step;
                } else {
                    if mask.y>=0.0 && mask.x>0.0 {
                        reflection=select(2u,3u,ray_history_uv(start+dir*(distance+h.t)).z>0.0);
                        break;
                    }
                    distance=past_hit(distance+h.t);
                    origin=start+dir*distance;
                }
            }
        }
    }
    // Estimate the variance of the indirect mean from complete spectra.
    // Individual wavelength responses can differ even for a white light.
    let batch=select(1u,16u,spectral);
    let cycles=samples/batch;
    // Split the first two glass interfaces within groups of 4–8 spectra
    // (or RGB paths). Keep at least two independent groups for variance.
    // The centre ray only selects a sampling strategy, never a path.
    // Deep alpha counts camera paths. Forced quotas compensate RGB but
    // would overstate coverage at weakly reflecting interfaces.
    let split=glass_pixel && cycles>=8u && deep_limit==0u;
    let groups=select(cycles,max(2u,(cycles+7u)/8u),split);
    var area_sum=vec3<f32>(0.0);
    var area_previous=vec3<f32>(0.0);
    var area_pilot=vec3<f32>(0.0);
    var area_scatter=0.0;
    var area_pilot_noise=0.0;
    var previous=vec3<f32>(0.0);
    var scatter=0.0;
    var diagonal=vec3<f32>(0.0);
    var cross_terms=vec3<f32>(0.0);
    var pilot_diagonal=vec3<f32>(0.0);
    var pilot_terms=vec3<f32>(0.0);
    var photon_variance=0.0;
    var mapped_flux=vec3<f32>(0.0);
    var first_receiver=0u;
    var second_receiver=0u;
    var second_flux=vec4<f32>(0.0);
    var guide_gain=vec2<f32>(0.0);
    if measure && grid!=0u {
        for(var j=32u;j<54u;j++){rt_out[at+j]=0u;}
    }
    // The pilot fixes the production budget once. Never truncate a
    // wavelength set or the correlated Fresnel groups on glass.
    let adaptive=tolerance>0.0 && !split && cycles>=12u;
    // Reserve independent cycles to check the initial estimate before
    // committing to a short render. Keep the whole pilot size fixed so
    // its contribution never depends on seeing a rare bright sample.
    let initial=min(16u,cycles/2u);
    let floor_cycles=max(4u,(cycles+3u)/4u);
    let validation=min(8u,floor_cycles/2u);
    let pilot=initial+validation;
    let minimum=max(4u,floor_cycles-validation);
    var pilot_mean=vec3<f32>(0.0);
    var upper_limit=0.0;
    var highlight=false;
    var stop=samples;
    var normalization=f32(samples);
    var beauty_sum=vec3<f32>(0.0);
    var beauty_scatter=0.0;
    var cycle_sum=vec3<f32>(0.0);
    var cycle_scatter=vec3<f32>(0.0);
    var pilot_paths=vec3<f32>(0.0);
    var pilot_noise=0.0;
    var start_cycle=0u;
    let sequence=rt_out[15];
    for(var s=0u;s<stop;s++){
        let seed=rt_out[6]+s*97u;
        let cycle=s/batch;
        var q=RefSequence(pixel,sequence,rt_out[6]);
        // What all wavelengths of a set draw alike.
        var joint=q;
        if sequence>0u {
            // Independent scrambles per wavelength and per validation
            // and production block. Never continue the pilot sequence
            // after using it to select a production count.
            var index=cycle;
            if adaptive && cycle>=initial {
                let start=select(initial,pilot,cycle>=pilot);
                index-=start;
                q.scramble+=start*7919u;
            }
            q.row+=index*99u;
            joint=q;
            q.scramble+=(s%batch)*3779u;
        }
        var offset=ref_pair(q,0u,seed,0u);
        if ((rt_out[7]&8u)!=0u){offset=vec2<f32>(0.5);}
        var d=ref_direction((vec2<f32>(pixel)+offset)/size);
        var o=ref_origin((vec2<f32>(pixel)+offset)/size);
        if thin_lens {
            // Keep the focal plane stationary as the ray origin moves
            // across the pupil. Centre-ray AOVs above remain unblurred.
            let aperture=ref_pair(q,1u,seed+4531u,0u);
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
        var matte_weight=1.0;
        if spectral {
            // Rotate each pixel's strata independently of the bounce RNG.
            band=(s+rt_out[6]+pixel.x*7u+pixel.y*11u)%16u;
            // Stratify refraction inside each observer band. Sampling
            // only the centre leaves gaps in a dispersed narrow beam.
            var jitter=ref_pair(q,2u,seed+30001u,0u).x;
            var compensation=1.0;
            if spectra!=0u && rt_out[spectra+1u]!=0u {
                let u=(f32(band)+jitter)/16.0;
                var prev=0.0;
                for(var i=0u;i<16u;i++){
                    let edge=bitcast<f32>(rt_out[spectra+2u+i]);
                    if u<edge {
                        band=i;
                        jitter=(u-prev)/(edge-prev);
                        compensation=1.0/(16.0*(edge-prev));
                        break;
                    }
                    prev=edge;
                }
            }
            let wavelength=400.0+20.0*f32(band);
            nm=mix(max(400.0,wavelength-10.0),min(700.0,wavelength+10.0),jitter);
            basis=spectral_basis(band);
            beta=spectral_response(band)*compensation;
            matte_weight=compensation;
        }
        var blocked=false;
        if rt_out[13]>0u {
            let uv=(vec2<f32>(pixel)+offset)/size;
            let aperture=lens_sample(rt_out[13],uv,ref_pair(q,1u,seed+4531u,0u));
            let angle=6.2831853*aperture.x;
            var axis=vec2<f32>(cos(angle),sin(angle));
            if frame.iris.w>0.0 && lens_number(rt_out[13]+6u)==0.0 {
                axis=pupil(uv*frame.viewport.xy,axis,angle);
            }
            let camera=mat3x3<f32>(frame.view[0].xyz,frame.view[1].xyz,frame.view[2].xyz);
            let ray=lens_ray(rt_out[13],camera*d,vec2<f32>(axis.x,-axis.y)*sqrt(aperture.y),nm,uv*2.0-1.0,hash2(pixel,seed+57217u).x,lens_diffraction(rt_out[13],nm,pixel,seed));
            o=eye+transpose(camera)*ray.point;
            d=transpose(camera)*ray.direction;
            beta*=ray.gain*aperture.z;
            matte_weight*=aperture.z*ray.mask;
            blocked=ray.gain<=0.0;
            if blocked && primary_count>0u {rt_out[primary_base+s]=0u;}
        }
        if primary_count!=0u && weighted_mattes {
            rt_out[primary_base+primary_count+s]=bitcast<u32>(matte_weight);
        }
        if polarized && !blocked {beta*=polar_begin(d);}
        // Air plus at most one new medium per bounce (limit <= 12).
        var media:array<u32,13>;
        var depth=0u;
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
        var see_lamps=visible_lamps;
#ifdef REFERENCE_CONNECT
        var paired=0xffffffffu;
        var previous_n=vec3<f32>(0.0);
        var paired_lamp=vec3<f32>(0.0);
        var paired_shadow=vec2<f32>(0.0);
#endif
        let table=rt_out[14];
        var before_deep=vec3<f32>(0.0);
        if deep_limit>0u {
            deep_camera=true;
            deep_depth=RT_FAR;
            deep_remaining=1.0;
            deep_light=vec3<f32>(0.0);
            before_deep=direct+indirect+emissive;
        }
        var in_scatter=false;
        var before_scatter=vec3<f32>(0.0);
        for(var bounce=0u;bounce<limit && !blocked;bounce++){
#ifdef REFERENCE_CONNECT
            let partner=paired;
            paired=0xffffffffu;
#endif
            let sample_id=seed+7u*bounce;
            let dim=3u+8u*bounce;
            let medium=media[depth];
#ifdef RAY_VOLUMES
            // Free flight uses an independent draw. Reusing a surface
            // dimension would condition its BSDF sample on a clear path.
            volume_tau = 0.0;
            volume_event = vec4<f32>(0.0);
            if (rt_out[16]&2u)!=0u && medium==0u {
                volume_tau = -log(max(1e-7,1.0-hash2(pixel,sample_id+41191u).x));
                volume_tau = max(1e-7,volume_tau);
            }
#endif
            if deep_camera {deep_beta=beta;}
            trace_blends=true;
            let flight=ref_transport(o,d,pixel,sample_id+1957u,medium);
            let h=flight.surface;
            if primary_count>0u && bounce==0u {rt_out[primary_base+s]=select(0u,h.inst+1u,h.hit);}
            if lens_guide && bounce==0u {
                // Moments in reciprocal metres. Misses have zero inverse
                // depth. Blocked pupil rays never entered this loop.
                let endpoint=flight.leg.start+flight.leg.direction*h.t;
                let z=-(frame.view*vec4<f32>(endpoint,1.0)).z;
                let diopter=select(0.0,1.0/max(z,0.001),h.hit);
                aperture_depth+=matte_weight*vec3<f32>(diopter,diopter*diopter,1.0);
            }
            let straight=flight.leg.distance==0.0;
            if chosen!=0u {
                if !straight || !h.hit || h.inst!=rt_out[chosen+1u] || h.tri!=rt_out[chosen+2u] {break;}
            }
            o=flight.leg.start;
            d=flight.leg.direction;
            if polarized && !straight {stokes=vec3<f32>(0.0);}
#ifdef RAY_VOLUMES
            if chosen==0u {
                let segment=beta*ref_spectrum(flight_light,basis);
                indirect+=segment;
                if separate && !in_scatter {passes[3]+=segment;}
            }
#endif
            indirect+=beta*ref_spectrum(flight.leg.backing,basis);
            beta*=select(flight.leg.gain,ref_spectrum(flight.leg.gain,basis),!straight);
            travelled+=flight.leg.distance;
#ifdef RAY_VOLUMES
            if volume_event.w>0.0 {
                // All later bounces now belong to this scattering event.
                if !in_scatter {before_scatter=indirect;in_scatter=true;}
                beta *= ref_spectrum(volume_event.rgb,basis);
                if polarized {stokes=vec3<f32>(0.0);}
                if all(abs(beta)<vec3<f32>(0.0001)) {break;}
                o += d*volume_event.w;
                travelled += volume_event.w;
                d = ref_phase_direction(d,volume_g,ref_pair(q,dim+2u,sample_id+4049u,0u));
                see_lamps=false;
                through_caster = 0u;
                specular_chain = false;
                gather_origin = false;
                regular = 0.0;
                continue;
            }
#endif
            var stop_at=select(RT_FAR,h.t,h.hit);
            var hit:LampHit;
            if see_lamps {
                hit=path_lamp_hit(o,d,stop_at,lamp_count);
                if hit.index!=0xffffffffu {stop_at=hit.t;}
            }
#ifndef RAY_VOLUMES
#ifndef REFERENCE_CONNECT
            if (rt_out[19]!=0u || frame.ray_splats!=0u) && medium==0u {
                let fx=ray_effects(o,d,stop_at,rt_out[19]);
                let lit_fx=beta*ref_spectrum(fx.rgb,basis);
                if bounce==0u {emissive+=lit_fx;}else{indirect+=lit_fx;}
                beta*=1.0-fx.a;
                if fx.a>=0.99999 {break;}
            }
#endif
#endif
            if see_lamps {
                if hit.index!=0xffffffffu {
                    if through_caster>0u && ref_mapped(pairs,hit.index,through_caster-1u) {break;}
                    if medium!=0u {beta*=ref_absorption(medium,hit.t,basis,nm);}
                    let gain=select(0.318309886,1.0,scene);
                    if deep_camera {deep_depth=deep_z(o+d*hit.t);}
                    let emitted=beta*ref_spectrum(path_lamp_color(hit,o,d)*gain,basis)*source_spectrum(spectra,hit.index+3u,nm);
                    if bounce==0u {
                        emissive+=emitted;
                        if primary_count>0u {rt_out[primary_base+s]=0u;}
                    }else{indirect+=emitted;}
                    if group_count>0u {ref_group(layer_base,hit.index+2u,emitted);}
                    break;
                }
            }
            if(!h.hit){
                if through_caster>0u && ref_mapped(pairs,0xfffffffcu,through_caster-1u) {break;}
                let sky=textureSampleLevel(rt_irradiance,rt_sampler,d,0,0.0).rgb;
                let environment=beta*ref_spectrum(sky,basis)*frame.env.x*source_spectrum(spectra,0u,nm);
                indirect+=environment;
                if separate && !in_scatter {passes[2]+=environment;}
                break;
            }
            var pos=o+d*h.t;
            let camera_hit=deep_camera;
            if camera_hit {deep_depth=deep_z(pos);deep_camera=false;}
            travelled+=h.t;
            var n=hit_normal(h);
            let front=dot(n,d)<0.0;
            if !front {n=-n;}
            let m=rt_instances[h.inst];
            let maps=ray_maps(h,19u);
            let mr=maps.mr;
            // The mesh's side, which offsets and photons keep.
            var side=n;
            let paint=ray_paint(h,pos,n,n,-d,maps);
            n=paint.normal;
            let hit_rough=paint.rough;
            let metal=paint.metal;
            let reflectance=ref_curve(m.offsets.w,0u,nm,1.0);
            let base_color=paint.base;
            let albedo=ref_spectrum(base_color,basis)*reflectance;
            var glow=ref_spectrum(paint.glow,basis)*ref_curve(m.offsets.w,1u,nm,1.0);
            if through_caster>0u && ref_mapped(pairs,0xfffffffdu,through_caster-1u) {glow=vec3<f32>(0.0);}
            if chosen!=0u {
                indirect+=beta*glow;
                if separate && !in_scatter {passes[1]+=beta*glow;}
                break;
            }
            if regular>0.0 && straight && any(glow!=vec3<f32>(0.0)) {
                let count=rt_out[table];
                let i=source_find(table+2u,count,h);
                if i<count {glow*=regular/(regular+source_pdf(table+2u,i,d,h.t));}
            }
            regular=0.0;
            let g=ref_glass(h);
            // Between the gather and a light, the map holds what its last
            // caster sends on. Panes let photons on to that caster, a
            // mirror without photons does not.
            let carries=g==0u && ref_polished(metal,hit_rough);
            if gather_origin {
                if ref_caster(pairs,h.inst) {through_caster=h.inst+1u;}
                else if g==0u {through_caster=0u;}
            }
            let bias=max(0.00003,0.000002*h.t);
            if medium!=0u {beta*=ref_absorption(medium,h.t,basis,nm);}
            if g!=0u {
                let thickness=ref_value(g+2u);
                let sheet=thickness>=0.0;
                let entering=front || sheet;
                // Share dielectric event samples across a wavelength set.
                // This avoids coloured speckle on neutral reflections.
                var event=ref_pair(joint,dim,rt_out[6]+cycle*97u+7u*bounce+4u,0u);
                if bounce==0u && !split && !adaptive {
                    let shift=hash2(pixel,rt_out[6]+2645u).x;
                    event.y=fract((f32(cycle)+event.y)/f32(cycles)+shift);
                }
                if !entering || event.x<ref_transmission(g,mr) {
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
                    let facet = ref_facet(n, d, eta, sheet, hit_rough, ref_pair(joint,dim+1u,rt_out[6]+cycle*97u+7u*bounce+14393u,0u));
                    var f = facet.fresnel;
                    var reflected_rgb=vec3<f32>(f.x);
                    if entering && (rt_coverage[m.offsets.w+6u]&0x00800000u)!=0u {
                        reflected_rgb=coated_glass(h,eta,-dot(d,facet.normal),f.x,nm,sheet && facet.alpha==0.0);
                        f.x=dot(reflected_rgb,vec3<f32>(0.33333333));
                    }
                    if separate && !in_scatter {passes[min(bounce,1u)]+=beta*glow;}
                    let shine=beta*glow;
                    if bounce==0u {emissive+=shine;} else {indirect+=shine;}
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
                    }else{
                        beta*=(vec3<f32>(1.0)-reflected_rgb)/max(1e-10,1.0-f.x);
                    }
                    let exit=ref_walk(facet,d,n,eta,sheet,reflect_ray,pixel,rt_out[6]+cycle*97u+7u*bounce);
                    if polarized {
                        beta*=polar_interface(d,exit.dir,facet,eta,sheet,reflect_ray);
                    }
                    if camera_hit && exit.through && bounce+1u<limit {
                        if any(shine!=vec3<f32>(0.0)) {
                            // The face glows in front of all that shows
                            // through it, and covers nothing.
                            deep_push(deep_depth,deep_depth,vec4<f32>(shine,0.0));
                            deep_light+=shine;
                        }
                        deep_camera=true;
                        deep_depth=RT_FAR;
                    }
                    d=exit.dir;
                    o=pos+select(n,-n,exit.through)*bias;
                    if exit.through && entering {beta*=albedo;}
                    if sheet {
                        beta*=ref_absorption(g,exit.distance*thickness,basis,nm);
                        o+=exit.offset*thickness;
                    }else if exit.through {
                        beta*=eta*eta;
                        if entering {depth++;media[depth]=g;}
                        else if !entering && depth>0u {depth--;}
                    }
                    continue;
                }
            }
            // Surface shading and emitters are unpolarized sources for
            // subsequent dielectric transport.
            if polarized {stokes=vec3<f32>(0.0);}
            var offset_m=max(0.0003,0.00002*h.t);
#ifdef REFERENCE_SKIN
            if front && metal==0.0 && m.offsets.w!=0u && (rt_coverage[m.offsets.w+6u]&0x00080000u)!=0u {
                let scatter=skin_walk(h,pos,n,basis,pixel,sample_id);
                if !any(scatter.weight>vec3<f32>(0.0)) {break;}
                pos=scatter.point;
                n=scatter.normal;
                side=n;
                beta*=scatter.weight;
                offset_m=0.000015;
            }
#endif
            o=pos+side*offset_m;
            let film=ray_film(h);
            let filmed=film.x>0.0 && film.z>0.0;
            let tint=base_color*reflectance;
            var optical=tint;
            var conductor=-1.0;
            if metal>0.0 && nm>0.0 {
                conductor=conductor_power(m.offsets.w,nm,select(-dot(n,d),1.0,scene),ref_ior(medium,nm));
                if conductor>=0.0 {optical=vec3<f32>(conductor);}
            }
            let coated=ray_f0(mix(vec3<f32>(0.04),optical,metal),-dot(n,d),film,nm);
            if grid!=0u && metal<1.0 {
                // Paths through glass and polished mirrors repeatedly hit
                // the same map. Their shared shot noise is not independent
                // across camera samples. Stop at the first diffuse gather.
                let receiver=measure && specular_chain;
                let gathered=ref_gather(grid,h.inst,pos,side,band,batch,receiver);
                var diffuse=albedo*(1.0-metal)*select(0.318309886,0.96,scene);
                // The diffuse lobe gets what the film lets through.
                if filmed {diffuse*=(vec3<f32>(1.0)-ref_spectrum(coated,basis))/select(1.0,0.96,scene);}
                let flux=beta*diffuse*gathered.flux;
                indirect+=flux;
                if separate && !in_scatter {passes[4]+=flux;}
                if receiver {
                    let gain=beta*diffuse;
                    let strength=dot(gain,gain);
                    // The same mesh can occur in front of glass and in
                    // reflection. Keep these paths separate even then.
                    let key=(h.inst+1u)|select(0u,0x80000000u,bounce==0u);
                    if first_receiver==0u && strength>0.0 {first_receiver=key;}
                    if second_receiver==0u && first_receiver!=key && strength>0.0 {second_receiver=key;}
                    let primary=first_receiver==key;
                    let secondary=second_receiver==key;
                    let estimate=vec4<f32>(gain*gathered.flux,dot(gain*gain,gathered.variance));
                    if primary {
                        mapped_flux+=estimate.rgb;
                        photon_variance+=estimate.w;
                    }else if secondary {
                        second_flux+=estimate;
                    }
                    // Additional receivers remain in the ordinary path
                    // estimate rather than sharing an incompatible guide.
                    if (primary && strength>guide_gain.x) || (secondary && strength>guide_gain.y) {
                        if primary {guide_gain.x=strength;} else {guide_gain.y=strength;}
                        let receiver_at=at+select(36u,47u,secondary);
                        rt_out[receiver_at]=key;
                        rt_out[receiver_at+1u]=bitcast<u32>(travelled);
                        ref_write(receiver_at+2u,pos);
                        rt_out[receiver_at+5u]=pack4x8unorm(vec4<f32>(n*0.5+0.5,1.0));
                        rt_out[receiver_at+6u]=pack4x8unorm(vec4<f32>(base_color,1.0));
                    }
                }
            }
            if !carries {
                through_caster=0u;
                gather_origin=false;
            }
            specular_chain=specular_chain && metal>=1.0 && hit_rough<=0.35;
#ifndef REFERENCE_CONNECT
#ifndef REFERENCE_SKIN
            var scene_lobes:PathLobes;
            if scene {scene_lobes=path_lobes(n,-d,tint*(1.0-metal),coated,clamp(hit_rough,0.045,1.0));}
            let sharp=visible_lamps && bounce+1u<limit && scene_lobes.rough<0.25;
#endif
#endif
            var probability=metal;
            var specular=select(albedo,vec3<f32>(conductor),conductor>=0.0)*metal;
            var matte=albedo*(1.0-metal);
            if filmed {
                specular=ref_spectrum(coated,basis);
                matte*=vec3<f32>(1.0)-specular;
                probability=max(metal,dot(specular,vec3<f32>(0.33333333)));
            }
            let response=select(matte*0.318309886,vec3<f32>(1.0),scene);
            var light=vec3<f32>(0.0);
            // One shadow traversal for both material models and all light
            // types. The direct DXIL writer inlines each traversal site.
            let openings=frame.openings[0].tint.w!=0.0;
            for(var path=0u;path<=16u;path++){
                if path!=0u {
                    let kind=frame.openings[path-1u].tint.w;
                    if kind==0.0 {break;}
                    if kind<3.0 {continue;}
                }
                let origin=select(pos+side*0.001,o,scene);
                let route=lamp_route(path,origin);
                let facing=route.rotation*n;
                for(var source=0u;source<lamp_count+2u;source++){
                    var start=o;
                    var l=vec3<f32>(0.0);
                    var reach=0.0;
                    var lamp=vec3<f32>(0.0);
                    var cloud=1.0;
                    var index=0xffffffffu-source;
                    var stochastic=false;
                    if source<2u {
                        let lunar=source==1u;
                        let channels=select(frame.light_extra.y,frame.light_extra.z,lunar);
                        let axis=select(-frame.sun_dir.xyz,-frame.moon_dir.xyz,lunar);
                        let strength=select(frame.sun_color.rgb,frame.moon_color.rgb,lunar);
                        if dot(facing,axis)<=0.0 || !hit_shares(channels) || (lunar && !any(strength>vec3<f32>(0.0))) {continue;}
                        let spread=select(frame.soft.x,frame.moon_color.w,lunar);
                        stochastic=spread>0.0;
                        l=cone_dir(select(normalize(axis),axis,lunar),spread*0.5,ref_pair(q,dim+2u,sample_id+1u+3u*source,source));
                        if openings || (channels & 256u)!=0u {reach=RT_FAR;}
                        if path!=0u {start=origin;}
                        lamp=ref_spectrum(strength,basis)*max(dot(facing,l),0.0);
                        let sky=select(pos,route.pos,path!=0u);
                        if lunar {cloud=moon_cloud_visibility(sky);} else {cloud=cloud_visibility(sky);}
#ifndef REFERENCE_CONNECT
#ifndef REFERENCE_SKIN
                        if scene {
                            var surface=scene_lobes;
                            surface.n=facing;
                            surface.v=route.rotation*(-d);
                            var day=path_reflect(surface,select(path_sunward(),axis,lunar),strength);
                            if path==0u && through_caster>0u && ref_mapped(pairs,index,h.inst) {day.specular=vec3<f32>(0.0);}
                            lamp=ref_spectrum(scene_lobes.diffuse*day.diffuse+day.specular,basis);
                        }
#endif
#endif
                    }else{
                        let k=source-2u;
                        index=k;
                        let site=select(pos,route.pos,path!=0u);
                        // Both material models use the same projected image
                        // and beam. Keep one copy of their filtering code.
                        var incident:PathReflected;
                        var diffuse=vec3<f32>(1.0);
                        var skip_gloss=false;
#ifndef REFERENCE_CONNECT
#ifndef REFERENCE_SKIN
                        if scene {
                            if !hit_shares(shadow_mask(k)) {continue;}
                            var surface=scene_lobes;
                            surface.n=facing;
                            surface.v=route.rotation*(-d);
                            incident=path_local(k,site,surface);
                            diffuse=surface.diffuse;
                            skip_gloss=sharp;
                            if path==0u && through_caster>0u && ref_mapped(pairs,k,h.inst) {incident.specular=vec3<f32>(0.0);}
                        }
#endif
#endif
                        if !scene {incident.diffuse=local_irradiance(k,site,facing,route.rotation*(-d));}
                        let part=path_filter_lamp(k,site,incident,skip_gloss);
                        let local=diffuse*part.diffuse+part.specular;
                        if !any(local>vec3<f32>(0.0)) {continue;}
                        lamp=ref_spectrum(local,basis);
                        if openings || light_shadows(k) {
                            start=origin;
                            let shape=rt_lights[k].direction_type.w;
                            var shadow_point=rt_lights[k].position_range.xyz;
                            if scene || shape>=1.5 {
                                stochastic=shape>=1.5 || rt_lights[k].color_shadow.w>0.0;
                                shadow_point=path_light_point(k,route.pos,ref_pair(q,dim+3u,sample_id+401u+k*13u,k));
                            }
#ifdef REFERENCE_CONNECT
                            // Both estimators condition on the same shadow
                            // sample. The tube outline depends on the hit.
                            if path==0u && k==partner && straight {
                                shadow_point=paired_lamp;
                                if is_tube(shape) {shadow_point=tube_point(k,route.pos,paired_shadow);}
                                if g==0u && film.x<=0.0 && (m.offsets.w==0u || ref_value(m.offsets.w)>=0.0) {
                                    let x=flight.leg.start;
                                    if ref_clear(k,x,pos,paired_lamp,shadow_point,false) {
                                        lamp*=ref_balance(k,h,x,previous_n,pos,paired_lamp,false);
                                    }
                                }
                            }
#endif
                            let beam=shadow_point-route.pos;
                            let extent=length(beam);
                            if extent>select(0.001,0.002,scene) {l=beam/extent;reach=extent-0.001;}
                        }
                    }
                    var vis=vec3<f32>(cloud);
                    if path!=0u && reach==0.0 {continue;}
                    if reach>0.0 {vis*=lamp_filter(route,start,l,reach,nm,basis,pairs,index);}
                    if source==0u && bounce==0u {sun+=dot(vis,vec3<f32>(0.33333333));}
                    lamp*=vis*source_spectrum(spectra,source+1u,nm);
                    light+=lamp;
                    if area_filter && bounce==0u && stochastic {
                        area_sum+=beta*response*lamp;
                    }
                    if group_count>0u {ref_group(layer_base,source,beta*response*lamp);}
                    if bounce==0u && source>=2u && index<32u && any(lamp>vec3<f32>(0.00001)) {indices|=1u<<index;}
                }
            }
            let lit=response*light;
            if separate && !in_scatter {passes[min(bounce,1u)]+=beta*glow;}
            if (bounce==0u){direct+=beta*lit;emissive+=beta*glow;}else{indirect+=beta*(lit+glow);}
            let rnd=ref_pair(q,dim+4u,sample_id+2u,0u);
            let pick=ref_pair(q,dim+5u,sample_id+3u,0u).x;
#ifndef REFERENCE_CONNECT
#ifndef REFERENCE_SKIN
            if scene {
                let next=path_bounce(scene_lobes,pick,rnd);
                see_lamps=sharp && next.gloss;
                // The map holds what the diffuse lobe gathers, not the gloss.
                if !next.gloss {gather_origin=grid!=0u && g==0u && !carries;through_caster=0u;}
                beta*=ref_spectrum(next.weight,basis);
                d=next.dir;
                if(all(abs(beta)<vec3<f32>(0.0001))){break;}
                continue;
            }
#endif
#endif
            see_lamps=false;
            if(pick<probability){
                see_lamps=visible_lamps;
                beta*=specular/max(probability,1e-10);
                d=cone_dir(reflected_direction(d,n),hit_rough*hit_rough,rnd);
                if(dot(n,d)<=0.0){break;}
            }else{
                beta*=matte/max(1.0-probability,1e-10);
                gather_origin=grid!=0u && g==0u && !carries;
                through_caster=0u;
                d=ref_diffuse(n,rnd);
#ifdef REFERENCE_CONNECT
                // Condition on a single lamp. All others retain their
                // ordinary direct terms, so no light-count multiplier.
                if medium==0u && bounce+1u<limit && frame.ray_light_count>0u &&
                   frame.openings[0].tint.w==0.0 {
                    let k=min(u32(hash2(pixel,sample_id+8801u).x*f32(frame.ray_light_count)),frame.ray_light_count-1u);
                    if light_shadows(k) {
                        paired=k;
                        previous_n=n;
                        var launch=ref_pair(q,dim+7u,sample_id+8821u,0u);
                        var point=ref_pair(q,dim+6u,sample_id+8731u,0u);
                        if table!=0u {
                            launch=hash2(pixel,sample_id+8821u);
                            point=hash2(pixel,sample_id+8731u);
                        }
                        paired_lamp=ref_launch_point(k,o,point);
                        paired_shadow=hash2(pixel,sample_id+8749u);
                        let add=beta*ref_connect(k,o,n,paired_lamp,launch,paired_shadow,nm,basis)*source_spectrum(spectra,k+3u,nm);
                        indirect+=add;
                        if group_count>0u {ref_group(layer_base,k+2u,add);}
                    }
                }
#endif
                if table!=0u && medium==0u && bounce+1u<limit {
                    let proposal=source_sample(table,o,n,d,ref_pair(q,dim+6u,sample_id+5189u,0u),ref_pair(q,dim+7u,sample_id+8011u,0u));
                    d=proposal.dir;
                    beta*=proposal.weight;
                    chosen=proposal.triangle;
                    regular=proposal.regular;
                }
            }
            if(all(abs(beta)<vec3<f32>(0.0001))){break;}
        }
        if deep_limit>0u {
            let rest=direct+indirect+emissive-before_deep-deep_light;
            deep_push(deep_depth,deep_depth,vec4<f32>(rest,deep_remaining));
            deep_camera=false;
        }
        if separate && in_scatter {passes[3]+=indirect-before_scatter;}
        if measure && s+1u==end*batch {
            // Reflected and transmitted paths in a group are correlated.
            // Measure variation between group means, weighted by their
            // path counts. Exclude the shared photon map.
            let paths=indirect-mapped_flux-second_flux.rgb-pilot_paths;
            let area=area_sum-area_pilot;
            if begin>start_cycle {
                let prior=f32((begin-start_cycle)*batch);
                let weight=f32((end-begin)*batch);
                let delta=(paths-previous)/weight-previous/prior;
                scatter+=dot(delta,delta)*weight*prior/(prior+weight);
                if covariance {
                    let weighted=delta*(weight*prior/(prior+weight));
                    diagonal+=weighted*delta;
                    cross_terms+=weighted*delta.yzx;
                }
                if area_filter {
                    let diff=(area-area_previous)/weight-area_previous/prior;
                    area_scatter+=dot(diff,diff)*weight*prior/(prior+weight);
                }
            }
            previous=paths;
            area_previous=area;
        }
        if confidence && s%batch+1u==batch {
            let total=(direct+indirect+emissive)/f32(batch);
            if cycle>0u {
                let delta=(total-cycle_sum)-cycle_sum/f32(cycle);
                cycle_scatter+=delta*delta*f32(cycle)/f32(cycle+1u);
            }
            cycle_sum=total;
        }
        if (probing || (adaptive && end<=pilot)) && s+1u==end*batch {
            let total=(direct+indirect+emissive)/f32(batch);
            let observation=total-beauty_sum;
            if begin>0u {
                let delta=observation-beauty_sum/f32(begin);
                beauty_scatter+=dot(delta,delta)*f32(begin)/f32(end);
            }
            beauty_sum=total;
            if end==initial {
                pilot_mean=total/f32(initial);
                let target2=max(0.000003,dot(pilot_mean,pilot_mean))*tolerance*tolerance;
                upper_limit=16.0*max(target2,beauty_scatter/f32(initial-1u));
            }
            if end>initial {
                let excess=max(vec3<f32>(0.0),observation-pilot_mean);
                if dot(excess,excess)>upper_limit {highlight=true;}
            }
            if adaptive && end==pilot && !highlight {
                let mean=total/f32(pilot);
                let variance=beauty_scatter/f32(pilot-1u);
                let target2=max(0.000003,dot(mean,mean))*tolerance*tolerance;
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
                    aperture_depth*=scale;
                    area_sum*=scale;
                    area_pilot=area_sum;
                    area_pilot_noise=area_scatter*f32(pilot*batch)/f32(pilot-1u)*scale*scale;
                    area_previous=vec3<f32>(0.0);
                    area_scatter=0.0;
                    if separate {for(var k=0u;k<5u;k++){passes[k]*=scale;}}
                    sun*=scale;
                    mapped_flux*=scale;
                    photon_variance*=scale;
                    second_flux*=scale;
                    // Independent variances of the two weighted sums.
                    pilot_paths=indirect-mapped_flux-second_flux.rgb;
                    pilot_noise=scatter*f32(pilot*batch)/f32(pilot-1u)*scale*scale;
                    if covariance {
                        let factor=f32(pilot*batch)/f32(pilot-1u)*scale*scale;
                        pilot_diagonal=diagonal*factor;
                        pilot_terms=cross_terms*factor;
                        diagonal=vec3<f32>(0.0);
                        cross_terms=vec3<f32>(0.0);
                    }
                    start_cycle=pilot;
                    previous=vec3<f32>(0.0);
                    scatter=0.0;
                }
            }
        }
    }
    if probing {
        rt_out[at]=bitcast<u32>(beauty_scatter);
        return;
    }
    if tolerance>0.0 || budgeted {
        rt_out[primary_base+matte_words]=stop;
        for(var j=stop;j<primary_count;j++){rt_out[primary_base+j]=0u;}
    }
    if measure {
        var path_noise=scatter/f32(samples*(groups-1u));
        var area_noise=area_scatter/f32(samples*(groups-1u));
        if start_cycle>0u {
            let count=stop/batch-start_cycle;
            let production_noise=scatter*f32(count*batch)/f32(count-1u);
            path_noise=(pilot_noise+production_noise)/(normalization*normalization);
            area_noise=(area_pilot_noise+area_scatter*f32(count*batch)/f32(count-1u))/(normalization*normalization);
        }
        if covariance {
            let count=stop/batch-start_cycle;
            let factor=select(f32(samples)/f32(groups-1u),f32(count*batch)/f32(count-1u),start_cycle>0u);
            let denom=normalization*normalization;
            ref_write(covariance_base,(pilot_diagonal+diagonal*factor)/denom);
            ref_write(covariance_base+3u,(pilot_terms+cross_terms*factor)/denom);
        }
        if area_filter {rt_out[area_base+3u]=bitcast<u32>(area_noise);}
        rt_out[at+31u]=bitcast<u32>(path_noise);
        if grid!=0u {
            // Average noise estimates within a band, then combine the
            // bands with squared weights.
            rt_out[at+32u]=bitcast<u32>(photon_variance/(normalization*f32(batch)));
            ref_write(at+33u,mapped_flux/normalization);
            rt_out[at+43u]=bitcast<u32>(second_flux.w/(normalization*f32(batch)));
            ref_write(at+44u,second_flux.rgb/normalization);
        }
    }
    // Spectral sums stay signed. The mean of clamped passes would be too
    // bright, so ReferenceFrame.Clip is the last step on the CPU.
    let inv=1.0/normalization;
    if separate {
        for(var k=0u;k<5u;k++){ref_write(deep_base+deep_words+3u*k,passes[k]*inv);}
    }
    if confidence {ref_write(error_base,cycle_scatter/f32(max(cycles,2u)-1u));}
    if lens_guide {ref_write(guide_base,aperture_depth*inv);}
    if area_filter {
        ref_write(area_base,area_sum*inv);
        if !measure {rt_out[area_base+3u]=0u;}
    }
    if deep_limit>0u {rt_out[deep_base]=deep_count;}
    ref_scale_groups(layer_base,group_count,inv);
    ref_write(at,direct*inv);
    ref_write(at+3u,indirect*inv);
    ref_write(at+6u,emissive*inv);
    rt_out[at+21u]=bitcast<u32>(sun*inv);
    rt_out[at+22u]=indices;
    rt_out[at+23u]=layers;
    rt_out[at+27u]=reflection;
}
