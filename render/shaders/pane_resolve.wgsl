#include "frame.wgsl"
#include "pane_pass.wgsl"
#include "fullscreen.wgsl"
#include "pupil.wgsl"

@vertex fn vs_main(@builtin(vertex_index) i:u32)->@builtin(position) vec4<f32>{
    return fullscreen(i,0.0);
}

// Convert one optical sample to premultiplied radiance and coverage.
fn pane_rgb(p:vec2<i32>,j:i32)->vec4<f32>{
    let sample=textureLoad(pane_colors,p,j,0);
    let a=1.0-exp(-sample.a);
    return vec4<f32>(sample.rgb*(a/max(sample.a,1e-6)),a);
}

fn pane_radius(z:f32)->f32{
    let d=frame.inv_proj[2].zw*z+frame.inv_proj[3].zw;
    return min(frame.focus.z,frame.focus.y*abs(1.0+frame.focus.x*d.y/d.x));
}

struct SheetSample {
    radiance:vec4<f32>,
    z:f32,
};

fn pane_at(p:vec2<i32>,j:i32,solid:f32)->SheetSample{
    var s:SheetSample;
    let depth=textureLoad(pane_depths,p,j,0);
    if depth>0.0 && depth>=solid {
        s.radiance=pane_rgb(p,j);
        s.z=depth;
    }
    if frame.focus.y<=0.0 {return s;}
    let own=pane_radius(depth);
    if s.z>0.0 && own<0.5 {return s;}
    // A background pane can only blur over the parts of the opaque scene
    // it actually precedes. Clear taps still count against coverage.
    let center=vec2<f32>(p)+0.5;
    let reach=select(frame.focus.z,own,s.z>0.0);
    var sum=s.radiance;
    var weight=1.0;
    var nearest=s.z;
    for(var k=1;k<=32;k++){
        let a=f32(k)*2.3999632;
        var axis=vec2<f32>(cos(a),sin(a));
        if frame.iris.w>0.0 {axis=pupil(center,axis,a);}
        let radius=sqrt(f32(k)/32.0)*reach;
        let q=clamp(vec2<i32>(center+axis*radius),vec2<i32>(0),vec2<i32>(frame.viewport.xy)-1);
        let z=textureLoad(pane_depths,q,j,0);
        if z>0.0 && z>=max(solid,textureLoad(pane_solid,q,0)){
            let tap=pane_radius(z);
            let cover=smoothstep(radius-0.5,radius+0.5,tap);
            if cover>0.0 {
                sum+=pane_rgb(q,j)*cover;
                nearest=max(nearest,z);
            }
        }
        weight+=1.0;
    }
    s.radiance=sum/weight;
    if s.z==0.0 {s.z=nearest;}
    return s;
}

@fragment fn fs_main(@builtin(position) coord:vec4<f32>)->@location(0) vec4<f32>{
    let p=vec2<i32>(coord.xy);
    let solid=textureLoad(pane_solid,p,0);
    var layers:array<SheetSample,12>;
    var count=0;
    for(var j=0;j<min(12,i32(frame.optical_blend)-1);j++){
        let s=pane_at(p,j,solid);
        if s.radiance.a<=0.0 {continue;}
        var at=count;
        while at>0 {
            if layers[at-1].z<=s.z {break;}
            layers[at]=layers[at-1];
            at--;
        }
        layers[at]=s;
        count++;
    }
    var result=vec4<f32>(0.0);
    for(var j=0;j<count;j++){
        let layer=layers[j].radiance;
        result=layer+(1.0-layer.a)*result;
    }
    return vec4<f32>(result.rgb/max(result.a,1e-6),result.a);
}
