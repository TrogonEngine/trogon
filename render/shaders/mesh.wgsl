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

fn clip_position(in: VSIn) -> vec4<f32> {
    return frame.view_proj * world_position(in);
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
