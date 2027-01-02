// Per-invocation storage for the camera branch. Each record holds an
// absolute, premultiplied light contribution and the coverage it removes.
// The CPU combines paths in depth order before dividing by visibility.
var<private> deep_base:u32;
var<private> deep_count:u32;
var<private> deep_camera:bool;
var<private> deep_depth:f32;
var<private> deep_remaining:f32;
var<private> deep_light:vec3<f32>;
var<private> deep_beta:vec3<f32>;

fn deep_z(p:vec3<f32>)->f32 {
    return clamp(-(frame.view*vec4<f32>(p,1.0)).z,0.0,RT_FAR);
}

fn deep_push(front:f32,back:f32,rgba:vec4<f32>){
    let j=deep_count;
    deep_count++;
    if j>=deep_limit {return;}
    let slot=deep_base+1u+6u*j;
    rt_out[slot]=bitcast<u32>(front);
    rt_out[slot+1u]=bitcast<u32>(back);
    rt_out[slot+2u]=bitcast<u32>(rgba.a);
    rt_out[slot+3u]=bitcast<u32>(rgba.r);
    rt_out[slot+4u]=bitcast<u32>(rgba.g);
    rt_out[slot+5u]=bitcast<u32>(rgba.b);
}

#ifdef RAY_VOLUMES
fn deep_interval(o:vec3<f32>,d:vec3<f32>,a:f32,b:f32,change:vec4<f32>){
    if !deep_camera || all(change==vec4<f32>(0.0)) {return;}
    let front=deep_z(o+d*a);
    let back=max(front,deep_z(o+d*b));
    let light=deep_beta*change.rgb;
    deep_push(front,back,vec4<f32>(light,deep_remaining*change.w));
    deep_light+=light;
}
#endif
