#include "frame.wgsl"
#include "rt_resolve_pass.wgsl"
#include "fullscreen.wgsl"

@vertex fn vs_main(@builtin(vertex_index) i:u32)->@builtin(position) vec4<f32>{
    return fullscreen(i,0.0);
}

fn guide_vec(k:u32)->vec3<f32>{
    return bitcast<vec3<f32>>(vec3<u32>(rt_result[k],rt_result[k+1u],rt_result[k+2u]));
}
fn guide_pose(id:u32)->mat4x4<f32>{
    let k=frame.ray_guide-12u*(id+1u);
    return transpose(mat4x4<f32>(
        vec4<f32>(guide_vec(k),bitcast<f32>(rt_result[k+3u])),
        vec4<f32>(guide_vec(k+4u),bitcast<f32>(rt_result[k+7u])),
        vec4<f32>(guide_vec(k+8u),bitcast<f32>(rt_result[k+11u])),
        vec4<f32>(0.0,0.0,0.0,1.0)));
}
fn virtual_image(point:vec3<f32>,plane:vec3<f32>,normal:vec3<f32>)->vec4<f32>{
    return vec4<f32>(point-2.0*dot(point-plane,normal)*normal,1.0);
}

@fragment fn fs_main(@builtin(position) pos:vec4<f32>)->@location(0) vec4<f32>{
    let cell=vec2<u32>(pos.xy)/2u;
    let k=frame.ray_guide+6u*(cell.y*((u32(frame.viewport.x)+1u)/2u)+cell.x);
    let subject=rt_result[k];
    if subject==0u {return vec4<f32>(0.0);}
    let px=cell*2u;
    let z=textureLoad(rt_resolve_depth,vec2<i32>(px),0);
    let local=textureLoad(rt_resolve_depth,vec2<i32>(pos.xy),0);
    if z<=0.0 || abs(z-local)>0.02*z {return vec4<f32>(0.0);}
    let ndc=(vec2<f32>(px)+0.5)*frame.viewport.zw*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0);
    let q=frame.inv_view_proj*vec4<f32>(ndc,z,1.0);
    let plane=q.xyz/q.w;
    let point=guide_vec(k+1u);
    let normal=normalize(unpack4x8snorm(rt_result[k+4u]).xyz);
    let reach=min(65504.0,distance(point,plane));
    let unknown=vec4<f32>(0.0,0.0,reach,0.0);
    if frame.temporal_weight<=0.0 {return unknown;}

    let object=guide_pose(subject-1u);
    let mirror=guide_pose(rt_result[k+5u]);
    let a=mirror[0].xyz;
    let b=mirror[1].xyz;
    let c=mirror[2].xyz;
    // Cofactor transform for normals, valid for nonuniform scaling.
    let prior_n=mat3x3<f32>(cross(b,c),cross(c,a),cross(a,b))*normal;
    if dot(prior_n,prior_n)<1e-12 || dot(object[0].xyz,object[0].xyz)==0.0 {return unknown;}
    let prior_point=(object*vec4<f32>(point,1.0)).xyz;
    let prior_plane=(mirror*vec4<f32>(plane,1.0)).xyz;
    let before=frame.motion_previous*virtual_image(prior_point,prior_plane,normalize(prior_n));
    let now=frame.view_proj*virtual_image(point,plane,normal);
    if before.w<=0.0 || now.w<=0.0 {return unknown;}
    let delta=before.xy/before.w-(now.xy/now.w-frame.temporal_jitter.xy);
    return vec4<f32>(clamp(delta,vec2<f32>(-2.0),vec2<f32>(2.0)),reach,1.0);
}
