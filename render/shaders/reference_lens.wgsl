// The aperture stop is the z=0 plane, with positive z towards the scene.
struct LensRay {
    point: vec3<f32>,
    direction: vec3<f32>,
    gain: f32,
};

fn lens_number(slot:u32)->f32 {return bitcast<f32>(rt_out[slot]);}

fn lens_ray(table:u32, pinhole:vec3<f32>, aperture:vec2<f32>, nm:f32)->LensRay {
    let blocked=LensRay(vec3<f32>(0.0),vec3<f32>(0.0,0.0,1.0),0.0);
    let gap=lens_number(table+1u);
    let film_point=pinhole.xy/(-pinhole.z)*lens_number(table+2u);
    var point=vec3<f32>(aperture*lens_number(table+3u),0.0);
    var dir=normalize(vec3<f32>(point.xy-film_point,gap));
    var gain=dir.z*dir.z*dir.z*dir.z;
    var index=1.0;
    for(var j=0u;j<rt_out[table];j++){
        let k=table+5u*(j+1u);
        let vertex=lens_number(k);
        let radius=lens_number(k+1u);
        let clear_radius=lens_number(k+2u);
        var next=lens_number(k+3u);
        if nm>0.0 {next=max(1.0,next+lens_number(k+4u)*(523655.0/(nm*nm)-1.5168));}
        var normal=vec3<f32>(0.0,0.0,-1.0);
        var travel=(vertex-point.z)/dir.z;
        if radius!=0.0 {
            let centre=vec3<f32>(0.0,0.0,vertex+radius);
            let delta=centre-point;
            let proj=dot(delta,dir);
            let det=radius*radius-dot(delta,delta)+proj*proj;
            if det<=0.0 {return blocked;}
            travel=proj-sign(radius)*sqrt(det);
            normal=normalize((point+travel*dir-centre)*sign(radius));
        }
        if travel<=0.0 {return blocked;}
        point+=travel*dir;
        if dot(point.xy,point.xy)>clear_radius*clear_radius {return blocked;}
        let cosine=-dot(dir,normal);
        let eta=index/next;
        let fresnel=ref_fresnel(cosine,eta,false);
        if cosine<=0.0 || fresnel.y<=0.0 {return blocked;}
        gain*=1.0-fresnel.x;
        dir=normalize(eta*dir+(eta*cosine-fresnel.y)*normal);
        if dir.z<=0.0 {return blocked;}
        index=next;
    }
    return LensRay(vec3<f32>(point.xy,lens_number(table+4u)-point.z)*0.001,vec3<f32>(dir.xy,-dir.z),gain);
}
