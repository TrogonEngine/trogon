// Evaluate the UV-dependent film outputs once when the ray material
// table changes. The material shader generator supplies the expressions.
#include "surface_projection.wgsl"
@group(0) @binding(0) var<storage,read_write> film_tile: array<u32>;
@group(0) @binding(1) var film_sampler: sampler;
@group(0) @binding(2) var film_color: texture_2d<f32>;
@group(0) @binding(3) var film_metal: texture_2d<f32>;
@group(0) @binding(4) var film_normal: texture_2d<f32>;
@group(0) @binding(5) var film_mask: texture_2d<f32>;

@compute @workgroup_size(8,8)
fn cs_film_tile(@builtin(global_invocation_id) id: vec3<u32>) {
    let uv = (vec2<f32>(id.xy) + 0.5) / 128.0;
    var film = vec2<f32>(1.0, 0.0);
    // @film_graph
    film_tile[id.y*128u+id.x] = pack2x16float(clamp(film,vec2<f32>(0.0),vec2<f32>(1.0,10000.0)));
}
