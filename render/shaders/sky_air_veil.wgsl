// The air in front of the opaque scene (god3.sky_air_veil). The sky already
// has its own.
#include "frame.wgsl"
#include "sky_air.wgsl"
#include "sky_air_depth.wgsl"
#include "fullscreen.wgsl"
#include "air_shadow.wgsl"

// Subtract just the occluded direct sunlight from the preintegrated
// atmosphere. Keep extinction, moonlight and multiple scattering intact.
fn hidden_sun(ray: vec3<f32>, distance: f32) -> vec3<f32> {
    if frame.sun_dir.w<=0.0 || frame.counts.y==0u || air_high() {return vec3<f32>(0.0);}
    let dir = ray/max(distance,1e-6);
    let view_cos = max(1e-5,-(frame.view*vec4<f32>(dir,0.0)).z);
    let end = min(distance,frame.cascade_splits[frame.counts.y-1u]/view_cos);
    let dt = end / 12.0;
    let km = dt*air.haze.w;
    let h = max(0.0,air.eye.w);
    let mu = dot(dir,air.eye.xyz);
    let nu = dot(dir,air.sun.xyz);
    let sun = (air.shape.x+h)*dot(air.sun.xyz,air.eye.xyz);
    var hidden = vec3<f32>(0.0);
    var through = vec3<f32>(1.0);
    for(var i=0u; i<12u; i++) {
        let d = (f32(i)+0.5)*dt;
        let p = frame.camera_pos.xyz + d*dir;
        let dark = 1.0-fog_visibility(p,d*view_cos,dir*(dt*0.25),true);
        let at = air_along(h,mu,d*air.haze.w);
        let offset = dir*d*air.haze.w;
        let density = air_dust(offset-dir*km*0.5,dir,km)/max(km,1e-12);
        let medium = air_medium(at.x,density);
        let step = exp(-medium.loss*km);
        if dark>0.0 {
            let single = medium.rayleigh*(3.0/(16.0*AIR_PI)*(1.0+nu*nu))+medium.haze*air_haze_phase(nu);
            let direct = air_sunlight(at.x,(sun+d*air.haze.w*nu)/at.y,air.sun.w)*dust_through(offset,air.sun.xyz);
            hidden += through*single*direct*dark*(1.0-step)/max(medium.loss,vec3<f32>(1e-9));
        }
        through *= step;
    }
    return hidden*air.sun_light.rgb*AIR_PI; // the scale of air_march
}

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
    let depth = textureLoad(air_depth, vec2<i32>(pos.xy), 0);
    if (depth <= 0.0) { return vec4<f32>(0.0); }
    let uv = pos.xy * frame.viewport.zw;
    let at = frame.inv_view_proj * vec4<f32>(uv.x * 2.0 - 1.0, 1.0 - uv.y * 2.0, depth, 1.0);
    let ray = at.xyz / at.w - frame.camera_pos.xyz;
    let d = length(ray);
    let veil = air_veil(uv, ray / max(d, 1e-6), d);
    return vec4<f32>(max(veil.rgb-hidden_sun(ray,d),vec3<f32>(0.0)) * frame.env.x, veil.a);
}
