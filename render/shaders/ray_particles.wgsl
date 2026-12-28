#include "particle_atlas.wgsl"
struct ParticleRayHit {
    distance: f32,
    color: vec4<f32>,
};

fn card_vector(at:u32)->vec3<f32>{
    return vec3<f32>(bitcast<f32>(rt_out[at]),bitcast<f32>(rt_out[at+1u]),bitcast<f32>(rt_out[at+2u]));
}

// Descend each overlapping subtree in preorder. A miss skips all its
// descendants in one step. Only the nearest layer competes with geometry.
fn reflected_card(start:vec3<f32>,dir:vec3<f32>,reach:f32)->ParticleRayHit{
    var node=frame.ray_particles;
    var hit=ParticleRayHit(0.0,vec4<f32>(0.0));
    if node==0u {return hit;}
    let finish=node+rt_out[node+3u];
    let inv=1.0/select(dir,vec3<f32>(1e-15),abs(dir)<vec3<f32>(1e-15));
    var closest=reach;
    while node<finish {
        let jump=rt_out[node+3u];
        let count=rt_out[node+7u];
        if box_t(card_vector(node),card_vector(node+4u),start,inv,closest)==BOX_MISS {
            node+=jump;
            continue;
        }
        node+=8u;
        for(var j=0u;j<count;j++){
            let k=node;
            let tex=rt_out[k+19u];
            node+=select(20u,28u,tex!=0u);
            let centre=card_vector(k);
            var across=card_vector(k+4u);
            var up=card_vector(k+8u);
            let fixed=dot(across,across)>0.5;
            if !fixed {
                let streak=dot(up,up)>0.5;
                if !streak {
                    up=select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(dir.y)>0.99);
                }
                across=cross(dir,up);
                if dot(across,across)<1e-8 {continue;}
                across=normalize(across);
                if !streak {up=cross(across,dir);}
            }
            let normal=cross(across,up);
            let third=bitcast<f32>(rt_out[k+18u]);
            if third>0.0 {
                // Maximum density on the ray in standard deviation units.
                let scale=vec3<f32>(bitcast<f32>(rt_out[k+7u]),bitcast<f32>(rt_out[k+11u]),third);
                let basis=transpose(mat3x3<f32>(across,up,normal));
                let delta=(basis*(centre-start))/scale;
                let axis=(basis*dir)/scale;
                let time=dot(delta,axis)/max(1e-16,dot(axis,axis));
                let v=delta-time*axis;
                let radius=dot(v,v);
                if time>0.00001 && time<closest && radius<=9.0 {
                    let alpha=min(0.999,bitcast<f32>(rt_out[k+15u])*exp(-0.5*radius));
                    if alpha>0.0 {
                        closest=time;
                        hit=ParticleRayHit(time,vec4<f32>(alpha*card_vector(k+12u),alpha));
                    }
                }
                continue;
            }
            let denom=dot(dir,normal);
            if abs(denom)<1e-6 {continue;}
            let t=dot(centre-start,normal)/denom;
            if t<=0.00001 || t>=closest {continue;}
            let v=start+dir*t-centre;
            let axis=vec2<f32>(dot(v,across),dot(v,up));
            let cs=bitcast<f32>(rt_out[k+16u]);
            let sn=bitcast<f32>(rt_out[k+17u]);
            let uv=vec2<f32>(cs*axis.x+sn*axis.y,cs*axis.y-sn*axis.x)/vec2<f32>(bitcast<f32>(rt_out[k+7u]),bitcast<f32>(rt_out[k+11u]));
            if any(abs(uv)>vec2<f32>(1.0)){continue;}
            let radial=max(0.0,1.0-dot(uv,uv));
            var shape=select(radial*radial,1.0,fixed);
            var color=vec4<f32>(1.0);
            if tex!=0u {
                let grid=vec4<f32>(card_vector(k+20u),bitcast<f32>(rt_out[k+23u]));
                var size=vec3<f32>(0.0);
                let frames=particle_frames(grid,u32(bitcast<f32>(rt_out[k+24u])),card_vector(k+25u),&size);
                let st=(vec2<f32>(0.5,-0.5)*uv+0.5)*size.xy;
                color=projection_texel(tex,7u,frames.xy+st);
                if size.z>0.0 {color=mix(color,projection_texel(tex,7u,frames.zw+st),size.z);}
                if color.a<=0.0 {continue;}
                shape=1.0;
            }
            if shape<=0.0 {continue;}
            let mode=bitcast<f32>(rt_out[k+3u]);
            let opacity=color.a*shape*clamp(bitcast<f32>(rt_out[k+15u]),0.0,1.0);
            let light=color.rgb*card_vector(k+12u)*select(opacity,shape,mode==2.0);
            closest=t;
            hit=ParticleRayHit(t,vec4<f32>(light,select(opacity,0.0,mode==1.0)));
        }
    }
    return hit;
}
