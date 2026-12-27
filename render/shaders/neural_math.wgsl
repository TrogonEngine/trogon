// Paged chains have one table word for each 32×32 region. The
// high nibble is the mip drop to the fallback, the rest is a relative
// word address. Each neighbour resolves its own page before filtering.
fn neural_page(page:u32,p:vec2<u32>) -> vec3<u32> {
    let q=(p>>vec2<u32>(page>>28u)) & vec2<u32>(31u);
    return vec3<u32>((page&0x0fffffffu)+4u*(q.y/4u*8u+q.x/4u),q);
}

// Four aligned maps retain independent centres, scales and decoders.
// Their two latent words are shared at the end of a ten-word record.
fn neural_block(model:u32,at:u32,flags:u32)->vec2<u32>{
    if (flags&131072u)!=0u {
        let slot=(flags>>18u)&3u;
        let index=(at-model-133u)/4u;
        let record=model+(4u-slot)*133u+index*10u;
        return vec2<u32>(record+slot*2u,record+8u);
    }
    return vec2<u32>(at,at+2u);
}

// The variable-rate directory selects a mean, a latent record or
// sixteen literal texels. A zero latent address denotes a direct colour.
fn neural_variable(model:u32,entry:u32,p:vec2<u32>)->vec2<u32>{
    let at=model+(entry&0x3fffffffu);
    let pixel=(p.y%4u)*4u+p.x%4u;
    return vec2<u32>(at+select(0u,pixel,(entry&0x80000000u)!=0u),
                     select(0u,at+2u,(entry&0x40000000u)!=0u));
}

fn bytes4(word:u32) -> vec4<i32> {
    return vec4<i32>((vec4<u32>(word)>>vec4<u32>(0u,8u,16u,24u)) & vec4<u32>(255u));
}

fn signed4(word:u32) -> vec4<i32> {
    return bytes4(word^0x80808080u)-vec4<i32>(128);
}

fn neural_finish(center:vec4<i32>,scale:vec4<i32>,sum:vec4<i32>,flags:u32)->vec4<f32>{
    // Match CPU nearest-byte rounding with the two int8 denominators.
    let v=clamp((center*16129+scale*4*sum+vec4<i32>(8064))/16129,vec4<i32>(0),vec4<i32>(255));
    return neural_color(v,flags);
}

fn neural_color(v:vec4<i32>,flags:u32)->vec4<f32>{
    let rgba=vec4<f32>(v)/255.0;
    if (flags>>24u)!=0u {
        let scale=f32(1u<<(flags>>24u));
        return vec4<f32>(min(vec3<f32>(65504.0),rgba.rgb*rgba.rgb*scale),rgba.a);
    }
    if (flags&0x0000ff00u)==0u {return rgba;}
    // Convert sRGB before filtering or writing to an sRGB attachment.
    let c=rgba.rgb;
    let linear=select(pow((c+0.055)/1.055,vec3<f32>(2.4)),c/12.92,c<=vec3<f32>(0.04045));
    return vec4<f32>(linear,rgba.a);
}
