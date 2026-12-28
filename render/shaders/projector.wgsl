// The area light table has 64x64 entries. Each subsequent distribution
// has a header followed by 256x256 unsigned eight-bit values.
fn projector_tap(start:u32,p:vec2<u32>)->f32 {
    let i=p.y*256u+p.x;
    let cell=lighting_row(start+1u+i/16u);
    let k=(i/4u)%4u;
    let word=select(select(cell.x,cell.y,k==1u),select(cell.z,cell.w,k==3u),k>=2u);
    return f32((word>>((i%4u)*8u))&255u)/255.0;
}
fn projector_gain(light:Light,dir:vec3<f32>)->f32{
    if light.cone.w>=0.0 {return beam_attenuation(light,dir);}
    let start=4096u+(u32(-light.cone.w)-1u)*4097u;
    if start+4096u>=frame.ground_offset {return 1.0;}
    let axis=light.direction_type.xyz;
    let basis=select(vec3<f32>(0,1,0),vec3<f32>(0,0,1),abs(axis.y)>0.99);
    let right=normalize(cross(axis,basis));
    let q=vec2<f32>(dot(-dir,right),dot(dir,cross(right,axis)));
    let c=clamp(dot(-dir,axis),-1.0,1.0);
    var uv=vec2<f32>(0.5);
    if lighting_row(start).x!=0u {
        uv=vec2<f32>(fract(atan2(q.y,q.x+1e-9)/6.2831853+1.0),acos(c)/3.14159265);
    }else{
        if c<=0.0||light.direction_type.w<0.5{return 0.0;}
        let co=max(light.cone.x,1e-3); // 0 at 90 degrees would show one point
        uv+=q*0.5*co/(c*sqrt(max(1e-6,1.0-co*co)));
    }
    let st=clamp(uv,vec2<f32>(0.0),vec2<f32>(1.0))*255.0;
    let a=vec2<u32>(st);
    let b=min(a+vec2<u32>(1u),vec2<u32>(255u));
    let t=fract(st);
    // Keep the four bilinear taps at one call site on inlining targets.
    var taps:array<f32,4>;
    for(var i=0u;i<4u;i++){
        let corner=select(a,b,(vec2<u32>(i)&vec2<u32>(1u,2u))!=vec2<u32>(0u));
        taps[i]=projector_tap(start,corner);
    }
    return mix(mix(taps[0],taps[1],t.x),mix(taps[2],taps[3],t.x),t.y);
}
