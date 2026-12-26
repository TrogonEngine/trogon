#include "lit_vertex.wgsl"

// RG encodes the physical slot. B encodes the resident mip. Filtering the
// table would interpolate unrelated slots. Only the atlas is filtered.
fn virtual_coords(coords:vec2<f32>,level:u32)->vec2<f32>{
    let pages=textureDimensions(metal_rough_tex).x;
    let side=pages>>level;
    let count=vec2<f32>(f32(pages));
#ifdef VIRTUAL_REPEAT
    let grid=fract(coords)*count;
#else
    let grid=clamp(coords,vec2<f32>(0.0),vec2<f32>(1.0))*count;
#endif
    let cell=min(grid,count-vec2<f32>(1.0));
    let origin=select(vec2<u32>(0u),vec2<u32>(pages-2u*side,pages),level>0u);
    let index=origin+vec2<u32>(cell)/vec2<u32>(1u<<level);
    let page=round(textureLoad(metal_rough_tex,vec2<i32>(index),0)*255.0);
    let local=grid/exp2(page.z)-floor(cell/exp2(page.z));
    let tile=material.alpha.x;
    let pixel=page.xy*(tile+2.0)+vec2<f32>(1.0)+local*tile;
    return pixel/vec2<f32>(textureDimensions(base_color_tex));
}

// Take derivatives before wrapping UVs and before mapping to unrelated
// physical slots. Trilinear filtering is explicit across page boundaries.
fn virtual_sample(tex:texture_2d<f32>,coords:vec2<f32>)->vec4<f32>{
    let pages=f32(textureDimensions(metal_rough_tex).x);
    let uv=coords*(pages*material.alpha.x);
    let dx=dpdx(uv);
    let dy=dpdy(uv);
    let last=log2(pages);
    let lod=min(last,0.5*log2(max(1.0,max(dot(dx,dx),dot(dy,dy)))));
    let low=floor(lod);
    let a=virtual_coords(coords,u32(low));
    let b=virtual_coords(coords,u32(min(last,low+1.0)));
    return mix(textureSampleLevel(tex,material_sampler,a,0.0),textureSampleLevel(tex,material_sampler,b,0.0),lod-low);
}

fn virtual_base_color(coords: vec2<f32>) -> vec4<f32> {
    return virtual_sample(base_color_tex,coords);
}

#ifdef VIRTUAL_BASE_COLOR
#include "lit.wgsl"
#else
@fragment
fn fs_main(in: LitOut) -> @location(0) vec4<f32> {
    let color = virtual_base_color(in.uv);
    if cell_hidden(in.clip.xy, in.fade) { discard; }
    return vec4<f32>(color.rgb * in.color.rgb, 1.0);
}
#endif
