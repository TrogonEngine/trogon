fn fire_tap(base:u32,k:u32)->f32 {
    if k==0u {return 1.0;}
    let j=min(7u,k-1u);
    return bitcast<f32>(ltc_table[base+j/4u][j%4u]);
}

fn fire_through(base:u32,i:u32,ray:vec3<f32>,radius:f32)->f32{
    let v=ray/max(1e-8,abs(ray.x)+abs(ray.y)+abs(ray.z));
    let fold=(1.0-abs(v.yx))*select(vec2<f32>(-1.0),vec2<f32>(1.0),v.xy>=vec2<f32>(0.0));
    let uv=clamp((select(v.xy,fold,v.z<0.0)+1.0)*16.0-0.5,vec2<f32>(0.0),vec2<f32>(31.0));
    let t=radius*8.0;
    var sum=0.0;
    for(var j=0u;j<4u;j++){
        let offset=vec2<u32>(j%2u,j/2u);
        let weight=1.0-abs(fract(uv)-vec2<f32>(offset));
        let p=min(vec2<u32>(uv)+offset,vec2<u32>(31u));
        let at=fire_table(base,i)+2u*(p.x+p.y*32u);
        sum+=weight.x*weight.y*mix(fire_tap(at,u32(t)),fire_tap(at,u32(t)+1u),fract(t));
    }
    return sum;
}
