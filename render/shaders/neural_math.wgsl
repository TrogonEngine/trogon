fn bytes4(word:u32) -> vec4<i32> {
    return vec4<i32>((vec4<u32>(word)>>vec4<u32>(0u,8u,16u,24u)) & vec4<u32>(255u));
}

fn signed4(word:u32) -> vec4<i32> {
    return bytes4(word^0x80808080u)-vec4<i32>(128);
}

fn neural_finish(center:vec4<i32>,scale:vec4<i32>,sum:vec4<i32>,flags:u32)->vec4<f32>{
    // Match CPU nearest-byte rounding with the two int8 denominators.
    let v=clamp((center*16129+scale*4*sum+vec4<i32>(8064))/16129,vec4<i32>(0),vec4<i32>(255));
    let rgba=vec4<f32>(v)/255.0;
    if (flags&0x0000ff00u)==0u {return rgba;}
    // Convert sRGB before filtering or writing to an sRGB attachment.
    let c=rgba.rgb;
    let linear=select(pow((c+0.055)/1.055,vec3<f32>(2.4)),c/12.92,c<=vec3<f32>(0.04045));
    return vec4<f32>(linear,rgba.a);
}
