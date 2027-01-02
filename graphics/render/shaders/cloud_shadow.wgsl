#include "cloud_field.wgsl"

#ifdef TROGON_LIGHT_EXTRAS
fn shade_texel(p:vec2<i32>,pair:bool,high:bool)->vec2<f32>{
    let packed=cloud_shade_texel(clamp(p,vec2<i32>(0),vec2<i32>(511)));
    if !pair{return packed;}
    let upper=floor(packed/32.0);
    return select(packed-32.0*upper,upper,high)/31.0;
}

// Project onto each deck independently and interpolate after decoding.
// Receivers between layers see shadows from the upper deck only.
fn painted_shade(world:vec3<f32>,toward:vec3<f32>)->vec2<f32>{
    let pair=frame.cloud_upper_shade.y>0.0;
    var light=vec2<f32>(1.0);
    if toward.y<=0.02{return light;}
    for(var k=0u;k<select(1u,2u,pair);k++){
        let high=k!=0u;
        let deck=select(vec4<f32>(frame.cloud_shade.zw,frame.cloud_shade_look.yz),frame.cloud_upper_shade,high);
        let above=clamp((world.y-deck.x)*deck.y,0.0,1.0);
        if above>=1.0{continue;}
        let at=world.xz+toward.xz/max(toward.y,0.06)*(deck.x-world.y);
        let q=(at-frame.cloud_shade.xy)/frame.cloud_shade_look.x;
        let p=(q/(1.0+abs(q))*0.5+0.5)*512.0-0.5;
        let i=vec2<i32>(floor(p));
        let f=fract(p);
        let seen=mix(mix(shade_texel(i,pair,high),shade_texel(i+vec2<i32>(1,0),pair,high),f.x),
                     mix(shade_texel(i+vec2<i32>(0,1),pair,high),shade_texel(i+1,pair,high),f.x),f.y);
        light*=mix(vec2<f32>(1.0),seen,deck.zw*((1.0-above)*smoothstep(0.02,0.1,toward.y)));
    }
    return light;
}

fn moon_cloud_visibility(world: vec3<f32>) -> f32 {
    if (frame.cloud_shade_look.w <= 0.0) { return 1.0; }
    return painted_shade(world, -frame.moon_dir.xyz).y;
}
#else
fn moon_cloud_visibility(world: vec3<f32>) -> f32 { return 1.0; }
#endif

// Project a receiver towards the sun through the remaining bank. Sample
// only the broad field at three midpoints, independent of camera distance,
// view step budget and shadow cascades. Fade at grazing angles where the
// projected footprint grows without bound.
fn cloud_visibility(world: vec3<f32>) -> f32 {
#ifdef TROGON_LIGHT_EXTRAS
    if (frame.cloud_shade_look.w > 0.0) { return painted_shade(world, -frame.sun_dir.xyz).x; }
#endif
    let strength = frame.cloud_steps.w;
    let light = -frame.sun_dir.xyz;
    let layer = frame.cloud_layer;
    if (strength <= 0.0 || light.y <= 0.0 || world.y >= layer.x+layer.y) {
        return 1.0;
    }
    let flow = frame.cloud_flow;
    let bottom = max(layer.x,world.y);
    let samples = select(3,9,frame.storms[0].z>0.0);
    let stride = (layer.x+layer.y-bottom)/f32(samples);
    let slope = light.xz/max(0.04,light.y);
    let start = (world.xz+flow.xy+(bottom-world.y)*slope)*flow.z;
    let h = (bottom-layer.x)/layer.y;
    let step = vec3<f32>(slope.x*flow.z,1.0/layer.y,slope.y*flow.z)*stride;
    let first = vec3<f32>(start.x,h,start.y)+0.5*step;
    var density = 0.0;
    for (var i=0; i<samples; i=i+1) {
        density += cloud_field(first+f32(i)*step,select(0.0,0.20,samples>3),0.0).x;
    }
    let through = exp(-layer.z*density*stride/max(0.04,light.y));
    return mix(1.0,through,strength*smoothstep(0.0,0.10,light.y));
}
