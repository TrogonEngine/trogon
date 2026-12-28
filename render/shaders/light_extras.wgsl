// The lighting few scenes need, compiled only into the variant that
// light_extras.go picks.

// The light channels the surface is not in. The fragment shader sets it;
// what has no channels of its own (particles, decals, water) is in all.
var<private> surface_unshared: u32 = 0u;

// Two channel masks, given as the channels each leaves out, meet unless
// together they leave out all eight.
fn shares_channel(unshared: u32) -> bool {
    return ((unshared | surface_unshared) & 255u) != 255u;
}

// encodeLight adds the channels a light leaves out to its type as a
// fraction in 1/1024ths, too small to change the type other shaders read.
fn light_unshared(k: u32) -> u32 {
    return u32(fract(lights[k].direction_type.w * 4.0) * 256.0);
}

fn sun_channel() -> f32 {
    return select(0.0, 1.0, shares_channel(frame.light_extra.y));
}

#include "tube_geometry.wgsl"
#include "tube_integral.wgsl"
#include "light_image.wgsl"
#include "light_image_area.wgsl"
#include "moon.wgsl"

// The picture of the light at index k, from one, or 0: encodeLight adds it
// to the shadow slot in 1/128ths.
fn light_picture(k: u32) -> u32 {
    return u32(fract(lights[k].color_shadow.w) * 128.0 + 0.5);
}

// How wide a pixel is at world, over its distance from the light.
fn picture_pixel(world: vec3<f32>, to_light: f32) -> f32 {
    return 2.0 * length(world - frame.camera_pos.xyz) / (frame.proj[1][1] * frame.viewport.y * max(to_light, 1e-3));
}

// Probe the four quarters first. If blockers split the visible length,
// subdivide each quarter, reusing its midpoint at the finer level.
fn tube_visibility(base:u32,world:vec3<f32>,to:vec3<f32>,axis:vec3<f32>,coarse:f32)->f32 {
    if base==0u || ltc_table[base].w==0u {return coarse;}
    let center=world-to;
    let a=frame.view_proj*vec4<f32>(center-axis,1.0);
    let b=frame.view_proj*vec4<f32>(center+axis,1.0);
    if min(a.w,b.w)<=0.0 {return coarse;}
    let pixels=length((a.xy/a.w-b.xy/b.w)*frame.viewport.xy)*0.5;
    if pixels<6.0 {return coarse;}
    var open=0.0;
    var count=4u;
    for(var j=0u;j<count;j++) {
        var t=(f32(j)+0.5)*0.25;
        if j>=4u {
            let parts=count/4u;
            let k=j-4u;
            let side=k%(parts-1u);
            let sub=side+select(0u,1u,side>=parts/2u);
            t=(f32(k/(parts-1u))+(f32(sub)+0.5)/f32(parts))*0.25;
        }
        let beam=(2.0*t-1.0)*axis-to;
        let reach=max(length(beam),0.0001);
        let hit=world_trace(base,world,beam/reach,reach,true);
        open+=select(0.0,1.0,hit.w>=reach);
        if j==3u && ((open>0.0 && open<4.0) || abs(open*0.25-coarse)>0.08) {
            count=select(12u,20u,pixels>=24.0);
        }
    }
    return open/f32(count);
}

// A half slot identifies two cubes centered at the midpoints of the
// tube's halves. The same test applies to regular and virtual shadows.
fn tube_shadow(slot: f32, to: vec3<f32>, axis: vec3<f32>, world: vec3<f32>, n: vec3<f32>, spin: vec2<f32>) -> f32 {
    let pair = fract(slot) >= 0.5;
    let a = to + select(vec3<f32>(0.0), 0.5 * axis, pair);
    let first = slot_shadow(u32(slot) + local_shadow_face(a, vec4<f32>(0.0), 0.0), world, n, length(a), spin);
    if (!pair) { return first; }
    let b = to - 0.5 * axis;
    let second = slot_shadow(u32(slot) + 6u + local_shadow_face(b, vec4<f32>(0.0), 0.0), world, n, length(b), spin);
    return tube_visibility(frame.hair_info.w,world,to,axis,0.5*(first+second));
}

// tube_light adds the tube light at index k.
fn tube_light(k: u32, world: vec3<f32>, n: vec3<f32>, v: vec3<f32>, diffuse: vec3<f32>, f0: vec3<f32>, rough: f32, spin: vec2<f32>, recovered: vec3<f32>) -> vec4<f32> {
    let at = lights[k].position_range;
    let to = world - at.xyz;
    let cone = lights[k].cone;
    if (dot(n, to) >= abs(dot(n, cone.xyz)) + cone.w) {
        return vec4<f32>(0.0);
    }
    let t = tube_facing(to, cone.xyz, cone.w);
    let f = t.past / (at.w * at.w);
    if (f >= 1.0) {
        return vec4<f32>(0.0);
    }
    var window = (1.0 - f * f) * (1.0 - f * f);
    let slot = lights[k].color_shadow.w;
    if (slot >= 0.0) {
        window *= tube_shadow(slot, to, cone.xyz, world, n, spin);
        if (window <= 0.0) {
            return vec4<f32>(0.0);
        }
    }
    let integral = tube_integral(t,to,n,v,rough);
    let shine = (f0*integral.y+(vec3<f32>(1.0)-f0)*integral.z)*(vec3<f32>(1.0)+recovered);
    let diff = integral.x*window;
    let light = lights[k].color_shadow.rgb;
    return vec4<f32>(light * (diffuse * diff + shine * area_flakes(n,v,to,cone,rough) * window), skin_luma(light * diffuse) * diff);
}
