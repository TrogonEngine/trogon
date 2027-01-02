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

fn neural_address(model:u32,offset:u32,columns:u32,p:vec2<u32>,flags:u32)->vec3<u32>{
    var at=offset+4u*(p.y/4u*columns+p.x/4u);
    var q=p;
    if (flags&65536u)!=0u {
        let table=offset+(p.y/32u)*((columns+7u)/8u)+p.x/32u;
        let decoded=neural_page(model_word(table),p);
        at=model+decoded.x;
        q=decoded.yz;
    }
    var decoder=model+5u;
    if (flags&2097152u)!=0u {
        // Small maps share the weights preceding the entire bundle.
        decoder-=model_word(model+3u);
        at-=128u;
    }
    var block=neural_block(model,at,flags);
    if (flags&1048576u)!=0u {
        let entry=model_word(model+133u+(at-model-133u)/4u);
        block=neural_variable(model,entry,q);
    }
    return vec3<u32>(block.x,decoder+(q.y%4u)*4u+q.x%4u,block.y);
}

fn neural_texel(model:u32, offset:u32, columns:u32, p:vec2<u32>) -> vec4<f32> {
    let flags=model_word(model+4u);
    let address=neural_address(model,offset,columns,p,flags);
    let at=address.x;
    let pixel=address.y;
    let center=bytes4(model_word(at));
    if address.z==0u{return neural_color(center,flags);}
    let scale=bytes4(model_word(at+1u));
    var sum=vec4<i32>(0);
    for(var k=0u;k<8u;k++){
        let z=bitcast<i32>(model_word(address.z+k/4u)<<(24u-8u*(k%4u)))>>24u;
        sum+=signed4(model_word(pixel+16u*k))*z;
    }
    return neural_finish(center,scale,sum,flags);
}
