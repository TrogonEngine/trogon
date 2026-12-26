#include "word_texture.wgsl"
#include "neural_math.wgsl"

// Layout from neuraltexture.Compress. Header 5 words, eight weight rows
// of 16 packed RGBA values each, then 4 words per 4x4 latent block.

// Return the start word, columns, width and height of one resident mip.
fn neural_level(model:texture_2d<f32>, level:u32) -> vec4<u32> {
    var size=vec2<u32>(packed_word(model,1u),packed_word(model,2u));
    var base=133u;
    for(var j=0u;j<level;j++){
        let blocks=(size+3u)/4u;
        base+=blocks.x*blocks.y*4u;
        size=max(size/2u,vec2<u32>(1u));
    }
    return vec4<u32>(base,(size.x+3u)/4u,size);
}

fn neural_texel(model:texture_2d<f32>, offset:u32, columns:u32, p:vec2<u32>) -> vec4<f32> {
    let at=offset+4u*(p.y/4u*columns+p.x/4u);
    let pixel=5u+(p.y%4u)*4u+p.x%4u;
    let center=bytes4(packed_word(model,at));
    let scale=bytes4(packed_word(model,at+1u));
    var sum=vec4<i32>(0);
    for(var k=0u;k<2u;k++){
        let z=signed4(packed_word(model,at+2u+k));
        let row=pixel+64u*k;
        sum+=signed4(packed_word(model,row))*z.x+signed4(packed_word(model,row+16u))*z.y
            +signed4(packed_word(model,row+32u))*z.z+signed4(packed_word(model,row+48u))*z.w;
    }
    return neural_finish(center,scale,sum,packed_word(model,4u));
}

// Repeat each tap separately, including the neighbours across the seam.
// Filtering is in linear light, after per-texel reconstruction.
fn neural_bilinear(model: texture_2d<f32>, uv: vec2<f32>, info: vec4<u32>) -> vec4<f32> {
    let size = info.zw;
    let pos = fract(uv) * vec2<f32>(size) - vec2<f32>(0.5);
    let f = fract(pos);
    let a = vec2<u32>(vec2<i32>(floor(pos)) + vec2<i32>(size)) % size;
    let b = (a + 1u) % size;
    let x0 = neural_texel(model, info.x, info.y, a);
    let x1 = neural_texel(model, info.x, info.y, vec2<u32>(b.x, a.y));
    let y0 = neural_texel(model, info.x, info.y, vec2<u32>(a.x, b.y));
    let y1 = neural_texel(model, info.x, info.y, b);
    return mix(mix(x0, x1, f.x), mix(y0, y1, f.x), f.y);
}

fn neural_grad(model: texture_2d<f32>, uv: vec2<f32>, ux:vec2<f32>, uy:vec2<f32>) -> vec4<f32> {
    // Take derivatives before wrapping to avoid blurring repeat boundaries.
    let size = vec2<f32>(f32(packed_word(model,1u)), f32(packed_word(model,2u)));
    let dx = ux * size;
    let dy = uy * size;
    let last = (packed_word(model,4u) & 255u) - 1u;
    let level = min(0.5 * log2(max(1.0, max(dot(dx, dx), dot(dy, dy)))), f32(last));
    let info = neural_level(model, u32(level));
    let color = neural_bilinear(model, uv, info);
    if fract(level) == 0.0 { return color; }
    let next_size = max(info.zw / 2u, vec2<u32>(1u));
    let next_base = info.x + 4u * info.y * ((info.w + 3u) / 4u);
    let next = vec4<u32>(next_base, (next_size.x + 3u) / 4u, next_size);
    return mix(color, neural_bilinear(model, uv, next), fract(level));
}

fn neural_channel(model:texture_2d<f32>,uv:vec2<f32>)->vec4<f32>{
    return neural_grad(model,uv,dpdx(uv),dpdy(uv));
}
