// RG encodes the physical slot. B encodes the resident mip. Filtering the
// table would interpolate unrelated slots. Only the atlas is filtered.
fn virtual_coords(coords:vec2<f32>,level:u32)->vec2<f32>{
    let pages=textureDimensions(metal_rough_tex).x;
    let side=pages>>level;
    let count=vec2<f32>(f32(pages));
    let grid=select(clamp(coords,vec2<f32>(0.0),vec2<f32>(1.0)),fract(coords),(material.uv_sets.w&1024u)!=0u)*count;
    let cell=min(grid,count-vec2<f32>(1.0));
    let origin=select(vec2<u32>(0u),vec2<u32>(pages-2u*side,pages),level>0u);
    let index=origin+vec2<u32>(cell)/vec2<u32>(1u<<level);
    let page=round(textureLoad(metal_rough_tex,vec2<i32>(index),0)*255.0);
    let local=grid/exp2(page.z)-floor(cell/exp2(page.z));
    let tile=f32(material.uv_sets.y);
    let pixel=page.xy*(tile+2.0)+vec2<f32>(1.0)+local*tile;
    return pixel/vec2<f32>(textureDimensions(base_color_tex));
}

// Take derivatives before wrapping UVs and before mapping to unrelated
// physical slots. Trilinear filtering is explicit across page boundaries.
fn virtual_sample(tex:texture_2d<f32>,coords:vec2<f32>)->vec4<f32>{
    let pages=f32(textureDimensions(metal_rough_tex).x);
    let uv=coords*(pages*f32(material.uv_sets.y));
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
