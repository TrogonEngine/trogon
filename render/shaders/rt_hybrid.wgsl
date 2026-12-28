// Project a confirmed surface into both depth buffers. The previous HDR
// image has not yet been overwritten by this frame's opaque pass. History
// coordinates use the viewport, which may be smaller than its allocation.
fn ray_history_uv(p: vec3<f32>) -> vec3<f32> {
    let clip = frame.view_proj * vec4<f32>(p,1.0);
    if (clip.w<=0.0) { return vec3<f32>(0.0); }
    let ndc = clip.xyz/clip.w;
    let scale = vec2<f32>(0.5,-0.5);
    let uv = ndc.xy*scale+0.5;
    if (any(abs(ndc.xy)>=vec2<f32>(1.0))) { return vec3<f32>(0.0); }
    let z = textureLoad(rt_depth,vec2<i32>(uv*frame.viewport.xy),0);
    if (abs(z-ndc.z)>0.015*ndc.z) { return vec3<f32>(0.0); }
    let stable = ndc.xy-frame.temporal_jitter.xy;
    var prev = frame.temporal_clip*vec4<f32>(stable,ndc.z,1.0);
    if frame.motion_active!=0u && textureDimensions(rt_velocity).x>1u {
        let velocity=textureLoad(rt_velocity,vec2<i32>(uv*frame.viewport.xy),0);
        // A newly visible part has no correspondence. Zero is reserved
        // for static pixels, which follow the camera-only transform.
        if velocity.w<0.0 {return vec3<f32>(0.0);}
        if velocity.w>0.0 {
            prev=vec4<f32>(stable+velocity.xy,velocity.z,1.0);
        }
    }
    if (prev.w<=0.0 || prev.z<=0.0) { return vec3<f32>(0.0); }
    let old = prev.xyz/prev.w;
    let oldUV = (old.xy+frame.temporal_jitter.zw)*scale+0.5;
    let edge = min(oldUV,1.0-oldUV);
    let trust = smoothstep(0.0,0.065,min(edge.x,edge.y));
    if (trust<=0.0) { return vec3<f32>(0.0); }
    let depthUV = select(oldUV,old.xy*scale+0.5,frame.temporal_upscale!=0u);
    if (any(depthUV<vec2<f32>(0.0)) || any(depthUV>=vec2<f32>(1.0))) {return vec3<f32>(0.0);}
    let a = textureLoad(rt_previous_depth,vec2<i32>(depthUV*frame.output_size.xy),0).a;
    if (abs(a*a-old.z)>0.015*old.z) { return vec3<f32>(0.0); }
    return vec3<f32>(oldUV*frame.viewport.xy*frame.target_size.zw,trust);
}

// Keep the ray result near screen edges and during lighting changes.
// Screen samples recover full material detail omitted by the hit shader.
fn ray_screen_color(p: vec3<f32>, current: vec3<f32>) -> vec3<f32> {
    let old = ray_history_uv(p);
    if (old.z<=0.0) {return current;}
    let screen = textureSampleLevel(rt_previous_hdr,rt_sampler,old.xy,0.0).rgb;
    let delta = length(current-screen)/(0.03+length(current)+length(screen));
    let trust = old.z*(1.0-smoothstep(0.2,0.65,delta));
    return mix(current,screen,0.8*trust);
}

// Accumulate only through a matching receiver. A newly uncovered mirror,
// a changed emitter or an altered coverage mask discards the old estimate.
fn ray_filter(p: vec3<f32>, current: vec4<f32>, rough: f32) -> vec4<f32> {
    let old = ray_history_uv(p);
    if (old.z<=0.0) { return current; }
    // Per-pixel indirect light extends this texture downwards.
    let tall = f32(textureDimensions(rt_previous_hdr).y)/f32(textureDimensions(rt_previous_refl).y);
    let prior = textureSampleLevel(rt_previous_refl,rt_sampler,old.xy*vec2<f32>(1.0,tall),0.0);
    if (abs(prior.a-current.a)>0.1) {return current;}
    let delta = length(prior.rgb-current.rgb)/(0.02+length(prior.rgb)+length(current.rgb));
    let trust = old.z*(1.0-smoothstep(0.12,0.55,delta));
    let weight = frame.temporal_weight*trust*smoothstep(0.04,0.24,rough);
    return vec4<f32>(mix(current.rgb,prior.rgb,weight),current.a);
}

struct RaySurface {
    color: vec3<f32>,
    mirror: vec3<f32>,
    normal: vec3<f32>,
};

// UV derivatives on the hit triangle recover a tangent basis even
// when the ray reaches geometry completely outside the raster view. A
// header flag keeps the direction of the green channel that the mesh has.
fn mapped_hit_normal(hit:Hit, normal_xy:vec2<f32>)->vec3<f32>{
    let n=hit_normal(hit);
    let inst=rt_instances[hit.inst];
    let header=inst.offsets.w;
    if header==0u || rt_coverage[header+10u]==0u {return n;}
    let extra=rt_coverage[header+5u];
    let second=extra!=0u && (rt_coverage[header+6u]&4u)!=0u;
    let coords=select(rt_coverage[header+1u],extra,second);
    if coords==0u {return n;}
    let stride=select(2u,6u,second);
    let k=coords+(hit.tri-inst.offsets.y)*3u*stride;
    let uv=corner_uv(k);
    let a=corner_uv(k+stride)-uv;
    let b=corner_uv(k+stride*2u)-uv;
    let det=a.x*b.y-a.y*b.x;
    // Meshes in centimetres and dense grids have tiny edges. Compare with
    // the edges, not with a fixed size.
    if abs(det)<=1e-6*length(a)*length(b) {return n;}
    let i=hit.tri*3u;
    let e1=blas_tris[i+1u].xyz-blas_tris[i].xyz;
    let e2=blas_tris[i+2u].xyz-blas_tris[i].xyz;
    let inverse_rows=mat3x3<f32>(cross(inst.inv1.xyz,inst.inv2.xyz),cross(inst.inv2.xyz,inst.inv0.xyz),cross(inst.inv0.xyz,inst.inv1.xyz));
    let orientation=sign(dot(inst.inv0.xyz,inverse_rows[0]))*sign(det);
    let tangent=inverse_rows*normalize(e1*b.y-e2*a.y)*orientation;
    let other=inverse_rows*(e2*a.x-e1*b.x)*orientation;
    let projected=tangent-dot(tangent,n)*n;
    if !(dot(projected,projected)>1e-6*dot(tangent,tangent)) {return n;}
    let t=normalize(projected);
    let green=select(1.0,-1.0,(rt_coverage[header+6u]&0x00020000u)!=0u);
    let bitangent=cross(n,t)*(green*sign(dot(cross(n,t),other)));
    let xy=normal_xy*2.0-1.0;
    return normalize(n*sqrt(max(0.001,1.0-dot(xy,xy)))+xy.x*t+xy.y*bitangent);
}

#include "reservoir.wgsl"
#include "rt_glints.wgsl"

fn shade_ray(hit: Hit, hp: vec3<f32>, rd: vec3<f32>, cell: vec2<u32>, receiver: vec3<f32>, reuse: bool) -> RaySurface {
    let maps=ray_maps(hit,31u);
    var hn = mapped_hit_normal(hit,maps.normal_xy);
    if (dot(hn, rd) > 0.0) { hn = -hn; }
    let albedo = rt_instances[hit.inst].albedo.rgb * maps.base * surface_color(hit).rgb;
    let hit_rough = take_surface(rt_instances[hit.inst].albedo.w);
    let to_sun = -frame.sun_dir.xyz;
    var lit = 0.0;
    let nl = dot(hn, to_sun);
    if (nl > 0.0 && hit_shares(frame.light_extra.y)) {
        lit = nl * cloud_visibility(hp) * visibility(hp + hn * 0.01, normalize(to_sun), sun_reach(), false, frame.light_extra.y & 255u);
    }
    var light = hit_moon(hp, hn) + frame.sun_color.rgb * lit + reflected_ambient(hp, hn)*maps.occlusion;
    let emission = rt_instances[hit.inst].emission;
    let mr = maps.mr;
    let metallic = emission.w * mr.b;
    let rough = hit_rough*mr.g;
    let film = ray_film(hit);
    let flakes = has_ray_glints(hit);
    // The coating modulates both the flake lobe and the next glossy
    // bounce. Evaluate the same interference term only once.
    let coated=ray_f0(mix(vec3<f32>(0.04),albedo,metallic),-dot(hn,rd),film,0.0);
    var sparkle = vec3<f32>(0.0);
    if (reuse && !flakes && frame.reservoir_bank != 0u && frame.ray_light_count > 8u) {
        light += sample_lights(cell, receiver, hit.inst, hp, hn, -rd);
    } else {
        if flakes {
            ray_glints(hit,hp,rd,hn,receiver);
        }
        // The diffuse reservoir does not sample narrow specular peaks.
        // Walk the sun and local sources once for a flaked surface.
        for (var i = select(1u,0u,flakes); i <= frame.ray_light_count; i++) {
            var source = frame.sun_color.rgb*lit;
            var toward = to_sun;
            var angular = 0.0;
            if i>0u {
                let k = i-1u;
                source = reflected_local(k,hp,hn,-rd);
                light += source;
                if flakes {
                    let delta = rt_lights[k].position_range.xyz-hp;
                    let dist = max(length(delta),0.0001);
                    toward = delta/dist;
                    if rt_lights[k].direction_type.w>=2.0 {
                        let side = rt_lights[k].cone;
                        angular = min(1.0,max(length(side.xyz),abs(side.w))/dist);
                    }
                }
            }
            if flakes && any(source>vec3<f32>(0.0)) {
                sparkle += source*flake_specular(hn,-rd,toward,coated,rough,angular);
            }
        }
    }
    let color = emission.rgb * maps.glow + albedo * (1.0 - metallic) * light + sparkle;
    let gloss = 1.0-smoothstep(0.05,0.25,rough);
    if film.x>0.0 && film.z>0.0 {
        return RaySurface(color,coated*gloss,hn);
    }
    return RaySurface(color,albedo*(metallic*gloss),hn);
}
