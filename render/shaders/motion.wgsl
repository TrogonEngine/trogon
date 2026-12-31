#include "frame.wgsl"
#include "lit_pass.wgsl"
#include "material.wgsl"
#include "mesh.wgsl"
#include "prior_wind.wgsl"

struct MotionOut {
#ifdef TROGON_IMPOSTOR
    @location(9) picture_a:vec4<f32>,
    @location(10) picture_b:vec4<f32>,
    @location(11) @interpolate(flat) picture_mix:vec4<f32>,
#endif
    @builtin(position) @invariant clip: vec4<f32>,
    @location(0) previous: vec4<f32>,
    @location(1) uv: vec2<f32>,
    @location(2) alpha: f32,
    @location(3) @interpolate(flat) fade: f32,
    @location(5) @interpolate(flat) owner: f32,
#ifdef TROGON_VERTEX_EXTRA
#ifndef STREAM_MOTION
    @location(4) uv1: vec2<f32>,
#endif
#endif
};

#ifdef MORPHED
// The motion record at byte 80 contains the previous morph, palette,
// object index and fade. A single uint4 frees location 14 for coverage.
struct MotionInput {
    @location(0) pos: vec3<f32>,
    @location(1) normal: vec3<f32>,
    @location(2) uv: vec2<f32>,
    @location(3) tangent: vec4<f32>,
    @location(4) m0: vec4<f32>,
    @location(5) m1: vec4<f32>,
    @location(6) m2: vec4<f32>,
    @location(7) m3: vec4<f32>,
    @location(8) color: vec4<f32>,
    @location(9) history: vec4<u32>,
#ifdef SKINNED
    @location(10) joints_in: vec4<f32>,
    @location(11) weights: vec4<f32>,
#endif
    @location(15) morphs: u32,
    @builtin(vertex_index) vertex: u32,
};
#endif

@vertex fn vs_main(
#ifdef MORPHED
                   src:MotionInput,
#else
                   raw:VSIn,
#endif
#ifdef SKINNED
                   @location(13) prior:vec2<f32>,
#else
                   @location(10) a:vec4<f32>, @location(11) b:vec4<f32>,
                   @location(12) c:vec4<f32>, @location(13) d:vec4<f32>,
#endif
#ifdef TROGON_VERTEX_EXTRA
#ifdef MORPHED
                   @location(14) extra:vec4<u32>,
#else
#ifndef STREAM_MOTION
                   @location(15) extra:vec4<u32>,
#endif
#endif
#endif
#ifdef STREAM_MOTION
                   @location(15) prior_position:vec3<f32>,
#endif
                   ) -> MotionOut {
#ifdef MORPHED
    var raw: VSIn;
    raw.pos = src.pos;
    raw.normal = src.normal;
    raw.tangent = src.tangent;
    raw.uv = src.uv;
    raw.m0 = src.m0;
    raw.m1 = src.m1;
    raw.m2 = src.m2;
    raw.m3 = src.m3;
    raw.color = src.color;
    raw.fade = bitcast<f32>(src.history.w);
    raw.morphs = src.morphs;
    raw.vertex = src.vertex;
#ifdef SKINNED
    raw.joints_in = src.joints_in;
    raw.weights = src.weights;
    raw.palette = src.history.y;
#endif
    let shape = morph_vertex(raw);
    let in = shape.vertex;
    var last = raw;
    last.morphs = src.history.x;
    var before = morph(last);
#else
    let in = impostor(raw, frame.view_proj);
    var before = in;
#ifdef STREAM_MOTION
    before.pos = prior_position;
#endif
#endif
#ifdef SKINNED
    let model = joints[u32(prior.y)];
    before.palette = u32(prior.x);
#else
    let model = mat4x4<f32>(a,b,c,d);
#endif
    before.m0 = model[0];
    before.m1 = model[1];
    before.m2 = model[2];
    before.m3 = model[3];
    var v:MotionOut;
    v.clip=clip_position(in);
    let old_world = model_of(before)*vec4<f32>(before.pos,1.0);
    var old_place = prior_wind_position(old_world,before.pos.y,before.uv.y,material.wind_bend);
#ifdef TROGON_IMPOSTOR
    if picture_pivot.w>0.0 {
        let anchor=model_of(before)*picture_pivot;
        old_place=old_world+(prior_wind_position(anchor,1.0,1.0,picture_bend)-anchor);
    }
#endif
    if (material.push.x > 0.0 && frame.grass_info.z != 0u) {
        old_place += vec4<f32>(grass_lean(grass_at(old_world.xyz,model_of(before)[3].y,frame.grass_prior,true),before.pos.y*length(model_of(before)[1].xyz)),0.0);
    }
    v.previous=screen_position(before,frame.motion_previous,old_place);
    v.uv=in.uv;
    v.alpha=in.color.a;
#ifdef TROGON_VERTEX_EXTRA
#ifdef MORPHED
    v.uv1=extra_uv1(extra)+shape.uv1;
    v.alpha*=clamp(extra_color(extra).a+shape.tint.a,0.0,1.0);
#else
#ifndef STREAM_MOTION
    v.uv1=extra_uv1(extra);
    v.alpha*=extra_color(extra).a;
#endif
#endif
#endif
    v.fade=in.fade;
    v.owner=raw.color.r;
#ifdef TROGON_IMPOSTOR
    v.picture_a=picture_a;
    v.picture_b=picture_b;
    v.picture_mix=picture_mix;
#endif
    return v;
}

// XY is current-to-previous displacement in stable NDC. Z is expected
// reverse depth there. W distinguishes valid, untracked and new parts.
@fragment fn fs_main(v:MotionOut) -> @location(0) vec4<f32> {
    var uv = v.uv;
#ifdef TROGON_VERTEX_EXTRA
#ifndef STREAM_MOTION
    uv = material_uv(v.uv,v.uv1,0u);
#endif
#endif
#ifdef TROGON_IMPOSTOR
    let alpha = material.base_color.a*v.alpha*picture_sample(base_color_tex,v.picture_a,v.picture_b,v.picture_mix).a;
#else
    let alpha = material.base_color.a*v.alpha*material_alpha(uv);
#endif
    if (material.alpha.z>0.5 && alpha<material.alpha.x) || cell_hidden(v.clip.xy,v.fade) {discard;}
    // Very faint coverage leaves the opaque surface in control.
    if (material.alpha.z<0.0 && alpha<0.25) {discard;}
    let tag = select(v.owner,clamp(sqrt(v.clip.z),0.0001,0.999),material.alpha.z<0.0);
#ifdef WEIGHTED_MOTION
    let coverage = clamp(alpha,0.0,1.0);
    let density = -log(max(1.0-coverage,0.00001));
    if v.previous.w<=0.0 {return vec4<f32>(0.0,0.0,density,0.0);}
#else
    // A newly visible pane still seeds its own depth for the next frame.
    if v.previous.w<=0.0 {return vec4<f32>(0.0,0.0,0.0,-tag);}
#endif
    let old=v.previous.xyz/v.previous.w;
    let now=v.clip.xy*frame.viewport.zw*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0)-frame.temporal_jitter.xy;
#ifdef WEIGHTED_MOTION
    return vec4<f32>((old.xy-now)*coverage,density,coverage);
#else
    return vec4<f32>(old.xy-now,old.z,tag);
#endif
}
