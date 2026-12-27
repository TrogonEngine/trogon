// A node stores two bounds, a forward skip address and a primitive count.
fn fog_box_test(lo:vec3<f32>,hi:vec3<f32>,p:vec3<f32>,inv:vec3<f32>)->bool{
    let a=(lo-p)*inv;
    let b=(hi-p)*inv;
    let first=min(a,b);
    let last=max(a,b);
    return max(0.005,max(first.x,max(first.y,first.z)))<=min(last.x,min(last.y,last.z));
}

fn fog_open(p:vec3<f32>,d:vec3<f32>)->f32{
    let inv=1.0/select(d,vec3<f32>(1e-10),abs(d)<vec3<f32>(1e-10));
    let end=u32(visibility_word(0).x);
    var i=1u;
    while i<end {
        let lo=visibility_word(i);
        let hi=visibility_word(i+1u);
        if !fog_box_test(lo.xyz,hi.xyz,p,inv){
            i=u32(lo.w);
            continue;
        }
        i+=2u;
        for(var j=0u;j<u32(hi.w);j++){
            let a=visibility_word(i);
            let b=visibility_word(i+1u).xyz;
            let c=visibility_word(i+2u).xyz;
            i+=3u;
            if a.w==0.0 {
                if fog_box_test(a.xyz,b,p,inv){return 0.0;}
                continue;
            }
            let h=cross(d,c);
            let det=dot(b,h);
            if abs(det)<1e-9 {continue;}
            let rel=p-a.xyz;
            let q=cross(rel,b);
            let uv=vec2<f32>(dot(rel,h),dot(d,q))/det;
            if min(uv.x,uv.y)>=0.0 && uv.x+uv.y<=1.0 && dot(c,q)/det>0.005 {return 0.0;}
        }
    }
    return 1.0;
}

fn fog_sky_visibility(p:vec3<f32>)->f32{
    var sky=fog_open(p,vec3<f32>(0.0,1.0,0.0))*2.0;
    for(var i=0u;i<4u;i++){
        let x=select(0.0,1.0,(i&1u)==0u);
        let sign_dir=select(-1.0,1.0,i<2u);
        sky+=fog_open(p,vec3<f32>(x*sign_dir,0.65,(1.0-x)*sign_dir));
    }
    return sky/6.0;
}
