// Estimate diffuse transfer from visible depth samples in view space.
// Use the shorter one-sided derivatives at silhouettes. Background and
// off-screen taps carry zero radiance, never the viewport's edge colour.
fn ssgi_point(q:vec2<f32>)->vec3<f32>{
    let v=frame.inv_proj*lens_clip(q,lens_depth(q));
    return v.xyz/max(v.w,1e-7);
}

fn ssgi_axis(q:vec2<f32>,p:vec3<f32>,step:vec2<f32>)->vec3<f32>{
    let a=ssgi_point(q+step)-p;
    let b=p-ssgi_point(q-step);
    return select(a,b,abs(a.z)>abs(b.z));
}

fn screen_bounce(uv:vec2<f32>)->vec3<f32>{
    let q=(floor(uv*frame.viewport.xy)+0.5)*frame.viewport.zw;
    if lens_depth(q)<=0.0 {return vec3<f32>(0.0);}
    let p=ssgi_point(q);
    let dx=ssgi_axis(q,p,vec2<f32>(frame.viewport.z,0.0));
    let dy=ssgi_axis(q,p,vec2<f32>(0.0,frame.viewport.w));
    let n=cross(dy,dx);
    let normal=n*inverseSqrt(max(dot(n,n),1e-20));
    let radius=clamp(0.75/max(length(dy),1e-5),3.0,48.0);
    var axis=vec2<f32>(1.0,0.0);
    var light=vec3<f32>(0.0);
    for(var i=0;i<16;i++){
        axis=vec2<f32>(-0.737369*axis.x-0.67549*axis.y,0.67549*axis.x-0.737369*axis.y);
        let tap=q+round(axis*(1.0+radius*(f32(i)+0.5)/16.0))*frame.viewport.zw;
        if any(tap<=vec2<f32>(0.0)) || any(tap>=vec2<f32>(1.0)) || lens_depth(tap)<=0.0 {continue;}
        let delta=ssgi_point(tap)-p;
        let d2=dot(delta,delta);
        let weight=max(0.0,dot(normal,delta)*inverseSqrt(max(d2,1e-10))-0.025)*(1.0-smoothstep(0.0,1.0,d2));
        let c=textureLoad(hdr,vec2<i32>(tap*frame.viewport.xy),0).rgb;
        light+=clamp(c,vec3<f32>(0.0),vec3<f32>(8.0))*weight;
    }
    return light*(frame.screen_bounce_gain/16.0);
}
