#include "gaussian_integral.wgsl"
fn ply(i:u32)->u32 {return rt_coverage[i];}
#include "ply_ranges.wgsl"
#include "ply_radiance.wgsl"

fn splat_vec(i:u32)->vec3<f32>{
    return bitcast<vec3<f32>>(vec3<u32>(ply(i),ply(i+1u),ply(i+2u)));
}

struct SplatRay {
    t:f32,
    opacity:f32,
    radiance:vec3<f32>,
};

fn splat_hit(rec:u32,start:vec3<f32>,dir:vec3<f32>,reach:f32)->SplatRay{
    var hit:SplatRay;
    let header=ply(rec);
    let index=ply(rec+1u);
    var first=0u;
    var base=0u;
    var chunk=0u;
    var tint=0u;
    var center:vec3<f32>;
    var scale:vec3<f32>;
    var right:vec3<f32>;
    var up:vec3<f32>;
    var opacity=0.0;
    if header!=0u {
        first=ply(header+7u);
        if first==0u {return hit;}
        base=first+ply(first+1u);
        chunk=first+4u+(index/256u)*ply(first);
        let vertex=base+4u*index;
        center=ply_range(chunk,ply_unit(ply(vertex)));
        let rot=ply_rotation(ply(vertex+1u));
        scale=exp(ply_range(chunk+6u,ply_unit(ply(vertex+2u))));
        right=ply_rotate(rot,vec3<f32>(1.0,0.0,0.0));
        up=ply_rotate(rot,vec3<f32>(0.0,1.0,0.0));
        tint=ply(vertex+3u);
        opacity=f32(tint&255u)/255.0;
    } else {
        center=splat_vec(rec+2u);
        scale=splat_vec(rec+5u);
        right=splat_vec(rec+8u);
        up=splat_vec(rec+11u);
        opacity=bitcast<f32>(ply(rec+17u));
    }
    let axes=transpose(mat3x3<f32>(right,up,cross(right,up)));
    let inv_scale=1.0/max(scale,vec3<f32>(1e-12));
    let origin=(axes*(start-center))*inv_scale;
    let beam=(axes*dir)*inv_scale;
    let speed=max(length(beam),1e-15);
    let unit=beam/speed;
    let peak=-dot(origin,unit);
    let d=origin+peak*unit;
    let radial=dot(d,d);
    if radial>9.0 || peak < -3.0 || peak>reach*speed+3.0 {return hit;}
    hit.t=clamp(peak/speed,0.0,reach);
    hit.opacity=min(0.999,opacity*exp(-0.5*radial)*splat_mass(-peak,reach*speed-peak));
    return hit;
}

fn splat_emission(rec:u32,dir:vec3<f32>)->vec3<f32>{
    let header=ply(rec);
    let index=ply(rec+1u);
    if header!=0u {
        let first=ply(header+7u);
        let base=first+ply(first+1u);
        let chunk=first+4u+(index/256u)*ply(first);
        let tint=ply(base+4u*index+3u);
        var dc=vec3<f32>(vec3<u32>(tint>>24u,(tint>>16u)&255u,(tint>>8u)&255u))/255.0;
        if ply(first)==18u {dc=ply_range(chunk+12u,dc);}
        return ply_radiance(first,index,base,dc,dir);
    }
    let tint=splat_vec(rec+14u);
    if index>0u {
            var sum=vec3<f32>(0.5)+0.2820947918*splat_vec(rec+18u);
            var basis=splat_basis(dir);
            for(var i=1u;i<index;i++) {
                sum+=basis[i-1u]*splat_vec(rec+18u+3u*i);
            }
        return tint*ply_linear(sum);
    }
    return tint;
}

struct SplatCursor {
    node:u32,
    finish:u32,
    leaves:u32,
    inv:vec3<f32>,
};

fn splat_cursor(dir:vec3<f32>)->SplatCursor{
    let root=frame.ray_splats;
    let inv=1.0/select(dir,vec3<f32>(1e-15),abs(dir)<vec3<f32>(1e-15));
    return SplatCursor(root,root+ply(root+3u),0u,inv);
}

fn next_splat(c:ptr<function,SplatCursor>,start:vec3<f32>,reach:f32)->u32{
    while (*c).node<(*c).finish {
        let at=(*c).node;
        if (*c).leaves>0u {
            (*c).leaves-=1u;
            (*c).node+=select(18u+3u*ply(at+1u),2u,ply(at)!=0u);
            return at;
        }
        if box_t(splat_vec(at),splat_vec(at+4u),start,(*c).inv,reach)==BOX_MISS {
            (*c).node+=ply(at+3u);
        }else{
            (*c).leaves=ply(at+7u);
            (*c).node+=8u;
        }
    }
    return 0u;
}

fn splat_transmittance(start:vec3<f32>,dir:vec3<f32>,reach:f32)->f32{
    var walk=splat_cursor(dir);
    var trans=1.0;
    while trans>=0.001 {
        let rec=next_splat(&walk,start,reach);
        if rec==0u {break;}
        trans*=1.0-splat_hit(rec,start,dir,reach).opacity;
    }
    return trans;
}

// Sort the nearest eight layers exactly. More distant layers contribute
// their product transmittance and opacity-weighted mean radiance.
fn trace_splats(start:vec3<f32>,dir:vec3<f32>,reach:f32)->vec4<f32>{
    var walk=splat_cursor(dir);
    var count=0u;
    var near_hits:array<SplatRay,8>;
    var far_color=vec4<f32>(0.0);
    var trans=1.0;
    while walk.node<walk.finish {
            let rec=next_splat(&walk,start,reach);
            if rec==0u {break;}
            var hit=splat_hit(rec,start,dir,reach);
            if hit.opacity<=0.0 {continue;}
            hit.radiance=splat_emission(rec,dir);
            for(var k=0u;k<count;k++){
                if hit.t<near_hits[k].t {
                    let prev=near_hits[k];
                    near_hits[k]=hit;
                    hit=prev;
                }
            }
            if count<8u {
                near_hits[count]=hit;
                count++;
            }else{
                trans*=1.0-hit.opacity;
                far_color+=vec4<f32>(hit.radiance,1.0)*hit.opacity;
            }
    }
    var result=vec4<f32>(far_color.rgb/max(far_color.a,1e-8),1.0)*(1.0-trans);
    while count>0u {
        count--;
        let hit=near_hits[count];
        result=mix(result,vec4<f32>(hit.radiance,1.0),hit.opacity);
    }
    return result;
}
