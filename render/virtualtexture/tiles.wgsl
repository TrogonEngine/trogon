#include "lit_vertex.wgsl"

@fragment
fn fs_main(in: LitOut) -> @location(0) vec4<f32> {
    let color = virtual_base_color(in.uv);
    if cell_hidden(in.clip.xy, in.fade) { discard; }
    return vec4<f32>(color.rgb * in.color.rgb, 1.0);
}
