fn ply_range(base:u32, t:vec3<f32>)->vec3<f32>{
    let a=bitcast<vec3<f32>>(vec3<u32>(ply(base),ply(base+1u),ply(base+2u)));
    let b=bitcast<vec3<f32>>(vec3<u32>(ply(base+3u),ply(base+4u),ply(base+5u)));
    return mix(a,b,t);
}
fn ply_unit(v:u32)->vec3<f32>{
    return vec3<f32>(f32(v>>21u),f32((v>>11u)&1023u),f32(v&2047u))/vec3<f32>(2047.0,1023.0,2047.0);
}
