// Draws each particle as a sphere: its nearest depth, or how thick it is.
#include "frame.wgsl"
#include "ao_pass.wgsl"
#include "liquid_pass.wgsl"
#include "liquid_look.wgsl"
#include "liquid_view.wgsl"
#include "view_ray.wgsl"
#include "liquid_share.wgsl"

struct LiquidSphere {
    @builtin(position) clip: vec4<f32>,
    @location(0) corner: vec2<f32>,
    @location(1) @interpolate(flat) center: vec4<f32>, // in view space; w radius
    @location(2) @interpolate(flat) foam: f32,
    @location(3) @interpolate(flat) velocity: vec3<f32>,
};

fn liquid_sphere(i: u32, at: vec4<f32>, grow: f32) -> LiquidSphere {
    var corners = array<vec2<f32>, 6>(vec2<f32>(-1.0, -1.0), vec2<f32>(1.0, -1.0), vec2<f32>(1.0, 1.0), vec2<f32>(-1.0, -1.0), vec2<f32>(1.0, 1.0), vec2<f32>(-1.0, 1.0));
    var out: LiquidSphere;
    if (at.w < 0.0) {
        out.clip = vec4<f32>(0.0, 0.0, -1.0, 1.0);
        return out;
    }
    let c = (frame.view * vec4<f32>(at.xyz, 1.0)).xyz;
    let share = liquid_share(at.w);
    let size = liquid.look.x * grow * mix(0.36, 1.0, share.y);
    out.corner = corners[i];
    out.center = vec4<f32>(c, size);
    out.foam = share.x;
    if (c.z > -LIQUID_NEAR - size) {
        // A sphere touching the eye can span the near plane. Its chord
        // starts at the eye and its density contributes to immersion.
        if grow>1.1 && c.z<size && length(c)<size*2.0+LIQUID_NEAR {
            out.clip=vec4<f32>(out.corner,0.5,1.0);
            return out;
        }
        out.clip = vec4<f32>(0.0, 0.0, -1.0, 1.0);
        return out;
    }
    let p = frame.proj * vec4<f32>(c + vec3<f32>(out.corner * size, 0.0), 1.0);
    out.clip = vec4<f32>(p.xy, 0.5 * p.w, p.w);
    return out;
}

@vertex
fn vs_near(@builtin(vertex_index) i: u32, @location(0) at: vec4<f32>) -> LiquidSphere {
    return liquid_sphere(i, at, 1.0);
}

// The distances along the view that the clip plane leaves of a pixel. The
// spheres write a depth of their own, so the near plane cannot cut them.
fn liquid_kept(pixel: vec2<f32>) -> vec2<f32> {
    return view_kept(frame.camera_pos.xyz, (vec4<f32>(liquid_ray(pixel), 0.0) * frame.view).xyz);
}

struct LiquidFront {
    @location(0) coverage:f32,
    @builtin(frag_depth) z:f32,
};

fn liquid_front(in: LiquidSphere) -> LiquidFront {
    let r2 = dot(in.corner, in.corner);
    if r2>1.0 {discard;}
    // Signed distance to the projected rim in pixels. The opaque depth
    // also limits the visible fraction along a solid intersection.
    let pitch = -2.0*in.center.z*frame.viewport.w/frame.proj[1].y;
    let radius=in.center.w/pitch;
    let area=clamp(0.5+radius*(1.0-sqrt(r2)),0.0,min(1.0,3.14159*radius*radius));
    if area<=0.0 {discard;}
    let half_chord = in.center.w * sqrt(max(0.0,1.0 - r2));
    let kept = liquid_kept(in.clip.xy);
    let away = max(kept.x, -in.center.z - half_chord);
    if away>min(kept.y, -in.center.z + half_chord) {discard;}
    let gap = liquid_away(vec2<i32>(in.clip.xy), textureLoad(scene_depth, vec2<i32>(in.clip.xy), 0))-away;
    if gap<0.0 {discard;}
    return LiquidFront(min(area,0.5+gap/pitch),LIQUID_NEAR / max(away, LIQUID_NEAR));
}

@fragment
fn fs_near(in: LiquidSphere) -> LiquidFront { return liquid_front(in); }

@vertex
fn vs_liquid_motion(@builtin(vertex_index) i: u32, @location(0) at: vec4<f32>, @location(1) velocity: vec4<f32>) -> LiquidSphere {
    var sphere = liquid_sphere(i, at, 1.0);
    sphere.velocity = velocity.xyz;
    return sphere;
}

struct LiquidMotionFront {
    @location(0) value: vec4<f32>,
    @builtin(frag_depth) z: f32,
};

@fragment
fn fs_liquid_motion(in: LiquidSphere) -> LiquidMotionFront {
    let front = liquid_front(in);
    return LiquidMotionFront(vec4<f32>(front.coverage, in.velocity), front.z);
}

@vertex
fn vs_thick(@builtin(vertex_index) i: u32, @location(0) at: vec4<f32>) -> LiquidSphere {
    if (at.w >= 16.0) {
        // Air scatters light without adding liquid thickness or changing
        // the depth moment used for refraction and immersion.
        var air = liquid_sphere(i,vec4<f32>(at.xyz, 15.0),0.5);
        air.foam = -1.0;
        return air;
    }
    return liquid_sphere(i, at, 1.15);
}

@fragment
fn fs_thick(in: LiquidSphere) -> @location(0) vec4<f32> {
    // This picture has half the resolution.
    let pixel = vec2<i32>(in.clip.xy) * 2;
    if in.center.z > -LIQUID_NEAR-in.center.w {
        let c=in.center.xyz;
        let ray=normalize(liquid_ray(in.clip.xy*2.0));
        let along=dot(c,ray);
        let r2=in.center.w*in.center.w;
        let half_span=sqrt(max(0.0,r2-dot(c,c)+along*along));
        let kept=liquid_kept(in.clip.xy*2.0)/-ray.z;
        let end=min(min(along+half_span,kept.y),liquid_away(pixel,textureLoad(scene_depth,pixel,0))/-ray.z);
        let start=max(kept.x,along-half_span);
        let chord=max(0.0,end-start)*liquid.look.y;
        // An eye before the clip plane is not in the liquid.
        let density=select(max(0.0,1.0-dot(c,c)/r2),0.0,kept.x>0.0||kept.y<=0.0);
        return vec4<f32>(chord,chord*in.foam,density*density,chord*max(0.0,-c.z));
    }
    let r2 = dot(in.corner, in.corner);
    if (r2 > 1.0) { discard; }
    if (-in.center.z - in.center.w > liquid_away(pixel, textureLoad(scene_depth, pixel, 0))) { discard; }
    let half_chord = in.center.w * sqrt(1.0 - r2);
    let kept = liquid_kept(in.clip.xy * 2.0);
    let before = max(0.0, kept.x + in.center.z + half_chord);
    let past = max(0.0, half_chord - in.center.z - kept.y);
    if (before + past >= 2.0 * half_chord) { discard; }
    let chord = (2.0 * half_chord - before - past) * liquid.look.y;
    if (in.foam < 0.0) { return vec4<f32>(0.0,0.55*chord,0.0,0.0); }
    return vec4<f32>(chord, chord * in.foam, 0.0, chord*(0.5*(before-past)-in.center.z));
}
@vertex
fn vs_sun(@builtin(vertex_index) i:u32,@location(0) at:vec4<f32>)->LiquidSphere{
    var corners = array<vec2<f32>,6>(vec2<f32>(-1,-1),vec2<f32>(1,-1),vec2<f32>(1,1),vec2<f32>(-1,-1),vec2<f32>(1,1),vec2<f32>(-1,1));
    var out:LiquidSphere;
    let c=liquid_light_coord(at.xyz);
    let radius=liquid.look.x*1.15*mix(0.36,1.0,liquid_share(at.w).y);
    out.corner=corners[i];
    out.center=vec4<f32>(0,0,c.z,radius);
    out.clip=vec4<f32>(c.xy+out.corner*(radius*c.w),select(-1.0,0.5,at.w>=0.0),1.0);
    return out;
}

@fragment
fn fs_sun(in:LiquidSphere)->@location(0) vec4<f32>{
    let chord=2.0*in.center.w*sqrt(max(0.0,1.0-dot(in.corner,in.corner)))*liquid.look.y;
    return vec4<f32>(chord,chord*in.center.z,0.0,0.0);
}
