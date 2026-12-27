#include "lit_vertex.wgsl"

// RG encodes the physical slot. B encodes the resident mip. Filtering the
// table would interpolate unrelated slots. Only the atlas is filtered.
fn virtual_coords(coords:vec2<f32>,level:u32)->vec4<f32>{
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
    return vec4<f32>(pixel/vec2<f32>(textureDimensions(base_color_tex)),page.z,page.w);
}

// Resolve the ancestor through the table at sample time. A recycled
// physical slot can never leak the previous occupant into a fade.
fn virtual_tap(tex:texture_2d<f32>,coords:vec2<f32>,level:u32,fade:f32)->vec4<f32>{
    let page=virtual_coords(coords,level);
    let fine=textureSampleLevel(tex,material_sampler,page.xy,0.0);
    let age=min(page.w,fade);
    if age>=255.0 {return fine;}
    var parent=virtual_coords(coords,u32(page.z)+1u);
    // Skip ancestors that arrived with this tile. The pinned root is
    // always settled, even while every intermediate level is in flight.
    for(var i=0u;i<12u;i++){
        if parent.w>=255.0 {break;}
        parent=virtual_coords(coords,u32(parent.z)+1u);
    }
    let coarse=textureSampleLevel(tex,material_sampler,parent.xy,0.0);
    return mix(coarse,fine,(age-1.0)/254.0);
}

#ifdef VIRTUAL_ANISO
fn virtual_line(tex:texture_2d<f32>,uv:vec2<f32>,axis:vec2<f32>,level:u32,taps:u32)->vec4<f32>{
    let stepUV=axis/f32(taps);
    let start=uv-0.5*f32(taps-1u)*stepUV;
    var sharedMip=level;
    var age=255.0;
    // Resolve all taps to a common resident mip. A newly selected mip
    // can itself be missing at another tap, so repeat up to root.
    for(var passIndex=0u;passIndex<12u;passIndex++){
        let test=sharedMip;
        age=255.0;
        for(var j=0u;j<taps;j++){
            let entry=virtual_coords(start+f32(j)*stepUV,test);
            age=min(age,entry.w);
            sharedMip=max(sharedMip,u32(entry.z));
        }
        if sharedMip==test {break;}
        age=255.0;
    }
    var sum=vec4<f32>(0.0);
    for(var j=0u;j<taps;j++){
        sum+=virtual_tap(tex,start+f32(j)*stepUV,sharedMip,age);
    }
    return sum/f32(taps);
}
#endif

fn virtual_footprint(dx:vec2<f32>,dy:vec2<f32>,last:f32)->f32{
    let major=max(dot(dx,dx),dot(dy,dy));
#ifdef VIRTUAL_ANISO
    let minor=min(dot(dx,dx),dot(dy,dy));
    return min(last,0.5*log2(max(1.0,max(minor,major/16.0))));
#else
    return min(last,0.5*log2(max(1.0,major)));
#endif
}

// Take derivatives before wrapping UVs and before mapping to unrelated
// physical slots. Trilinear filtering is explicit across page boundaries.
fn virtual_sample(tex:texture_2d<f32>,coords:vec2<f32>)->vec4<f32>{
    let pages=f32(textureDimensions(metal_rough_tex).x);
    let uv=coords*(pages*material.alpha.x);
    let dx=dpdx(uv);
    let dy=dpdy(uv);
    let last=log2(pages);
    let lod=virtual_footprint(dx,dy,last);
    let low=floor(lod);
    let high=min(last,low+1.0);
#ifdef VIRTUAL_ANISO
    let axis=select(dy,dx,dot(dx,dx)>=dot(dy,dy));
    let taps=u32(clamp(ceil(length(axis)/exp2(lod)),1.0,4.0));
    if taps>1u {
        let stepUV=axis/(pages*material.alpha.x);
        return mix(virtual_line(tex,coords,stepUV,u32(low),taps),virtual_line(tex,coords,stepUV,u32(high),taps),lod-low);
    }
#endif
    return mix(virtual_tap(tex,coords,u32(low),255.0),virtual_tap(tex,coords,u32(high),255.0),lod-low);
}

fn virtual_base_color(coords: vec2<f32>) -> vec4<f32> {
    return virtual_sample(base_color_tex,coords);
}

#ifdef VIRTUAL_FEEDBACK
@fragment
fn fs_main(in:LitOut)->@location(0) vec4<f32>{
    let pages=f32(textureDimensions(metal_rough_tex).x);
    let coords=lit_uv(in,0u);
    let texels=coords*(pages*material.alpha.x);
    let level=floor(virtual_footprint(dpdx(texels),dpdy(texels),log2(pages)));
    if cell_hidden(in.clip.xy,in.fade){discard;}
#ifdef VIRTUAL_REPEAT
    let uv=fract(coords);
#else
    let uv=clamp(coords,vec2<f32>(0.0),vec2<f32>(1.0));
#endif
    let side=pages/exp2(level);
    let cell=min(vec2<f32>(side-1.0),floor(uv*side));
    return vec4<f32>(cell,level,pages);
}
#else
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
#endif
