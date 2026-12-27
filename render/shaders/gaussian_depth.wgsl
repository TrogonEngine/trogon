#include "gaussian_integral.wgsl"

// Along the view ray, a 3D Gaussian becomes a scaled 1D Gaussian.
// Parameterize in metres of view depth so the endpoints agree with
// particle_depth.wgsl, including orthographic and off-axis cameras.
fn splat_visibility(input:QuadOut) -> f32 {
    let ndc = input.clip.xy*frame.viewport.zw*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0);
    let a = frame.inv_proj*vec4<f32>(ndc,1.0,1.0);
    let b = frame.inv_proj*vec4<f32>(ndc,0.5,1.0);
    let far_clip = frame.inv_proj*vec4<f32>(ndc,0.0,1.0);
    let origin = a.xyz/a.w;
    let delta = b.xyz/b.w-origin;
    let direction = delta/max(-delta.z,1e-20);
    var end = 1e30;
    if far_clip.w>0.0 { end = -far_clip.z/far_clip.w; }
    if textureDimensions(scene_distance).x>1u {
        let wall = textureLoad(scene_distance,vec2<i32>(input.clip.xy),0).r;
        if wall<65504.0 { end = min(end,wall); }
    }
    let proj = transpose(mat3x3<f32>(input.right,input.up,input.frames.xyz));
    let offset = proj*(origin-input.life.xyz);
    let slope = proj*direction;
    let inv_len = inverseSqrt(max(dot(slope,slope),1e-30));
    let unit = slope*inv_len;
    let centre = -dot(offset,unit);
    let through = splat_mass(-centre,(end+origin.z)/inv_len-centre);
    var opacity = 0.0;
    let d2 = dot(input.local,input.local);
    if d2<=1.0 { opacity = input.color.a*exp(-4.5*d2); }
    if input.life.w>0.0 {
        let closest = offset+centre*unit;
        let radial = dot(closest,closest);
        let volume = select(0.0,input.frames.w*exp(-0.5*radial),radial<=9.0);
        opacity = mix(opacity,volume,input.life.w);
    }
    return min(0.999,opacity*through);
}
