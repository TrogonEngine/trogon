fn fire_transmission(at:u32,side:u32,radius:f32)->f32{
    let a=unpack4x8unorm(ltc_table[at][side]);
    if radius<=a.x {return 1.0;}
    let b=unpack4x8unorm(ltc_table[at][side+1u]);
    if radius>=a.y {return b.w;}
    let t=clamp(6.0*(radius-a.x)/max(a.y-a.x,1e-6),0.0,6.0);
    let w=fract(t);
    if t<1.0 {return mix(1.0,a.z,w);}
    if t<2.0 {return mix(a.z,a.w,w);}
    if t<3.0 {return mix(a.w,b.x,w);}
    if t<4.0 {return mix(b.x,b.y,w);}
    if t<5.0 {return mix(b.y,b.z,w);}
    return mix(b.z,b.w,t-5.0);
}

fn fire_through(base:u32,i:u32,ray:vec3<f32>,radius:f32)->f32{
    let v=ray/max(1e-8,abs(ray.x)+abs(ray.y)+abs(ray.z));
    let fold=(1.0-abs(v.yx))*select(vec2<f32>(-1.0),vec2<f32>(1.0),v.xy>=vec2<f32>(0.0));
    let uv=clamp((select(v.xy,fold,v.z<0.0)+1.0)*32.0-0.5,vec2<f32>(0.0),vec2<f32>(63.0));
    var sum=0.0;
    for(var j=0u;j<4u;j++){
        let offset=vec2<u32>(j%2u,j/2u);
        let weight=1.0-abs(fract(uv)-vec2<f32>(offset));
        let p=min(vec2<u32>(uv)+offset,vec2<u32>(63u));
        let at=fire_table(base,i)+2u*(p.x/2u+(p.y/2u)*32u)+p.y%2u;
        sum+=weight.x*weight.y*fire_transmission(at,2u*(p.x%2u),radius);
    }
    return sum;
}
