// RGB holds the original packet index plus one. Zero is background.
#include "frame.wgsl"
#include "lit_pass.wgsl"
#include "material.wgsl"
#include "mesh.wgsl"

struct PickOut {
#ifdef TROGON_IMPOSTOR
    @location(9) picture_a:vec4<f32>,
    @location(10) picture_b:vec4<f32>,
    @location(11) @interpolate(flat) picture_mix:vec4<f32>,
#endif
    @location(6) @interpolate(flat) fade: f32,
    @builtin(position) @invariant clip: vec4<f32>,
    @location(0) uv: vec2<f32>,
    @location(1) color: vec4<f32>,
    @location(2) id: vec4<f32>,
#ifdef TROGON_VERTEX_EXTRA
    @location(3) uv1: vec2<f32>,
#endif
};

@vertex
fn vs_main(
    raw: VSIn,
#ifdef TROGON_VERTEX_EXTRA
    @location(13) extra: vec4<u32>,
#endif
) -> PickOut {
#ifdef MORPHED
    let shape = morph_vertex(raw);
    let in = shape.vertex;
#else
    let in = impostor(raw, frame.view_proj);
#endif
    var out: PickOut;
    out.clip = clip_position(in);
    out.clip -= vec4<f32>(frame.temporal_jitter.xy*out.clip.w,0.0,0.0);
    if frame.grade.w > 1.0 {
        out.clip = vec4<f32>(out.clip.xy*frame.viewport.xy*frame.output_size.zw,out.clip.zw);
    }
    out.fade = in.fade;
#ifdef TROGON_IMPOSTOR
    out.picture_a=picture_a;
    out.picture_b=picture_b;
    out.picture_mix=picture_mix;
#endif
    out.uv = in.uv;
    out.color = in.color;
#ifdef TROGON_VERTEX_EXTRA
#ifdef MORPHED
    out.uv1 = extra_uv1(extra) + shape.uv1;
    out.color *= clamp(extra_color(extra) + shape.tint, vec4<f32>(0.0), vec4<f32>(1.0));
#else
    out.uv1 = extra_uv1(extra);
    out.color *= extra_color(extra);
#endif
#endif
    // Picking has no reflection probe: the probe location holds the code.
    let code = in.probe;
    out.id = vec4<f32>(f32(code & 255u), f32((code >> 8u) & 255u), f32((code >> 16u) & 255u), 255.0) / 255.0;
    return out;
}

@fragment
fn fs_main(in: PickOut) -> @location(0) vec4<f32> {
    if (cell_hidden(in.clip.xy, in.fade)) { discard; }
    return in.id;
}

@fragment
fn fs_mask(in: PickOut) -> @location(0) vec4<f32> {
#ifdef TROGON_VERTEX_EXTRA
    let uv = material_uv(in.uv, in.uv1, 0u);
#else
    let uv = in.uv;
#endif
#ifdef TROGON_IMPOSTOR
    let a = material.base_color.a * in.color.a * picture_sample(base_color_tex,in.picture_a,in.picture_b,in.picture_mix).a;
#else
    let a = material.base_color.a * in.color.a * material_alpha(uv);
#endif
    if (a < select(material.alpha.x, 0.00001, material.alpha.z < 0.0)) {
        discard;
    }
    if (cell_hidden(in.clip.xy, in.fade)) { discard; }
    return in.id;
}
