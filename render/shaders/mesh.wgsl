#include "mesh_input.wgsl"
#include "material.wgsl"
#include "wind.wgsl"
#include "grass.wgsl"

fn world_position(in: VSIn) -> vec4<f32> {
    let model = model_of(in);
    let world = model * vec4<f32>(in.pos, 1.0);
    var place = wind_position(world,in.pos.y,in.uv.y,material.wind_bend);
#ifdef TROGON_IMPOSTOR
    if picture_pivot.w>0.0 {
        let anchor=model*picture_pivot;
        place=world+(wind_position(anchor,1.0,1.0,picture_bend)-anchor);
    }
#endif
    if (material.push.x <= 0.0 || frame.grass_info.z == 0u) { return place; }
    return place+vec4<f32>(grass_lean(grass_at(world.xyz,model[3].y,frame.grass_area,false),in.pos.y*length(model[1].xyz)),0.0);
}

// material_uv is the UV set a material texture samples: uv1 when bit slot
// of material.uv_sets.x is set (0 base colour, 1 metallic-roughness,
// 2 normal, 3 occlusion, 4 emissive), else uv.
fn material_uv(uv: vec2<f32>, uv1: vec2<f32>, slot: u32) -> vec2<f32> {
    return select(uv, uv1, (material.uv_sets.x & (1u << slot)) != 0u);
}

// Project the segment derivative without dividing by either endpoint's w.
// This keeps both sides parallel even as the line crosses the near plane.
fn screen_position(in: VSIn, vp: mat4x4<f32>, place: vec4<f32>) -> vec4<f32> {
    let p = vp * place;
    let size = material.push.y;
    if size == 0.0 { return p; }
    var offset = in.tangent.xy * size;
    if size < 0.0 {
        var d = vp * (model_of(in) * vec4<f32>(in.normal, 0.0));
        var side_sign = in.tangent.y;
#ifdef SKINNED
        if (in.joints_in.x >= 16384.0) {
            let peer = skin_model(in, vec4<u32>(in.joints_in) >> vec4<u32>(7u), in.tangent);
            d = vp * (peer * vec4<f32>(in.normal, 1.0));
            side_sign = select(-1.0, 1.0, in.joints_in.x >= 32768.0);
        }
#endif
        let axis = (d.xy * p.w - p.xy * d.w) * frame.viewport.xy;
        let side = vec2<f32>(-axis.y, axis.x) * inverseSqrt(max(dot(axis, axis), 1e-20));
        offset = side * (side_sign * -size);
    }
    return p + vec4<f32>(offset * p.w * frame.viewport.zw, 0.0, 0.0);
}

fn clip_position(in: VSIn) -> vec4<f32> {
    return screen_position(in, frame.view_proj, world_position(in));
}

fn cell_rank(pos: vec2<f32>) -> f32 {
    return fract(52.982 * fract(dot(floor(pos), vec2<f32>(0.06711, 0.00584))));
}

// Each pixel belongs to exactly one side of a transition, even where
// the two surfaces overlap. The pattern stays fixed across frames.
fn cell_hidden(pos: vec2<f32>, fade: f32) -> bool {
    if (fade == 0.0) { return false; }
    let rank = cell_rank(pos);
    return select((rank < fade), (rank >= -fade), fade < 0.0);
}

#ifdef TROGON_IMPOSTOR
#include "impostor.wgsl"
#else
fn impostor(raw:VSIn,view_proj:mat4x4<f32>)->VSIn{return raw;}
#endif
