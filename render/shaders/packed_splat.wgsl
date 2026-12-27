#include "ply_bounds.wgsl"
#include "ply_radiance.wgsl"
fn ply_colour(idx:u32,base:u32,dc:vec3<f32>,p:vec3<f32>)->vec3<f32>{
    let ray=select(p-frame.camera_pos.xyz,-vec3<f32>(frame.view[0].z,frame.view[1].z,frame.view[2].z),frame.proj[3].w!=0.0);
    return ply_radiance(0u,idx,base,dc,ray);
}
