#include "neural_math.wgsl"
// Layout from neuraltexture.Compress. Header 5 words, eight weight rows
// of 16 packed RGBA values each, then 4 words per 4x4 latent block.

// Return the start word, columns, width and height of one resident mip.
fn neural_level(model:u32, level:u32) -> vec4<u32> {
    var size=vec2<u32>(model_word(model+1u),model_word(model+2u));
    var base=model+133u;
    for(var j=0u;j<level;j++){
        let blocks=(size+3u)/4u;
        base+=blocks.x*blocks.y*4u;
        size=max(size/2u,vec2<u32>(1u));
    }
    return vec4<u32>(base,(size.x+3u)/4u,size);
}

fn neural_texel(model:u32, offset:u32, columns:u32, p:vec2<u32>) -> vec4<f32> {
    let at=offset+4u*(p.y/4u*columns+p.x/4u);
    let pixel=model+5u+(p.y%4u)*4u+p.x%4u;
    let center=bytes4(model_word(at));
    let scale=bytes4(model_word(at+1u));
    var sum=vec4<i32>(0);
    for(var k=0u;k<8u;k++){
        let z=bitcast<i32>(model_word(at+2u+k/4u)<<(24u-8u*(k%4u)))>>24u;
        sum+=signed4(model_word(pixel+16u*k))*z;
    }
    return neural_finish(center,scale,sum,model_word(model+4u));
}
