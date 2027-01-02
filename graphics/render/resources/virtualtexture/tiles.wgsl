#include "lit_vertex.wgsl"

#ifdef VIRTUAL_FEEDBACK
@fragment
fn fs_main(in:LitOut)->@location(0) vec4<f32>{
    let pages=f32(textureDimensions(metal_rough_tex).x);
    let texels=pages*virtual_tile();
    let last=log2(pages);
    var coords=lit_uv(in,0u);
    var lod=virtual_footprint(dpdx(coords*texels),dpdy(coords*texels),last);
    // Packed detail maps can follow the other UV set. Neighbouring pixels
    // take turns then, so that one image reports the tiles of both sets.
    let sets=material.uv_sets.x;
    let slot=select(2u,1u,((sets^(sets>>1u))&1u)!=0u);
    let other=lit_uv(in,slot);
    let other_lod=virtual_footprint(dpdx(other*texels),dpdy(other*texels),last);
    let cell_index=vec2<u32>(in.clip.xy);
    if virtual_mode(2048u) && ((sets^(sets>>slot))&1u)!=0u && ((cell_index.x+cell_index.y)&1u)!=0u {
        coords=other;
        lod=other_lod;
    }
    if cell_hidden(in.clip.xy,in.fade){discard;}
    let level=floor(lod);
    let side=pages/exp2(level);
    let cell=min(vec2<f32>(side-1.0),floor(virtual_wrap(coords)*side));
    return vec4<f32>(cell,level,pages);
}
#else
@fragment
fn fs_main(in: LitOut) -> @location(0) vec4<f32> {
    let color = virtual_base_color(in.uv);
    if cell_hidden(in.clip.xy, in.fade) { discard; }
    return vec4<f32>(color.rgb * in.color.rgb, 1.0);
}
#endif
