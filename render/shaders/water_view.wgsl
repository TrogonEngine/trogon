// Resolve the local waterline on a 10 cm sphere around the eye. A
// pixel-sized transition keeps a tilted crest stable during crossings.
fn water_coverage(uv:vec2<f32>)->f32 {
    let amount=frame.immersion.w;
    if amount<=0.0 || amount>=1.0 {return amount;}
    let height=frame.water_tint.w-frame.camera_pos.y;
    if abs(height)>0.1001 {return amount;}
    let near=frame.inv_view_proj*lens_clip(uv,1.0);
    let dir=normalize(near.xyz-frame.camera_pos.xyz*near.w);
    let probe=dir*0.1;
    let profile=frame.water_profile;
    let offset=dot(profile.xy,probe.xz)+dot(profile.zw,probe.xz*probe.xz);
    let footprint=0.1*frame.viewport.w/max(abs(frame.proj[1].y),0.01);
    return smoothstep(-footprint,footprint,height+offset-probe.y);
}

// through_water is what is left of the light at uv, the scene with its air,
// for an eye below the surface.
fn through_water(uv:vec2<f32>,light:vec3<f32>)->vec3<f32> {
    let wet=water_coverage(uv);
    if wet<=0.0 {return light;}
    let water_depth=lens_depth(uv);
    let clip=lens_clip(uv,water_depth);
    let homogeneous=frame.inv_view_proj*clip;
    let point=homogeneous.xyz/max(0.00001,homogeneous.w);
    let ray=point-frame.camera_pos.xyz;
    let dist=length(ray);
    var path=dist;
    let from_surface=frame.water_tint.w-frame.camera_pos.y;
    let rise=ray.y-dot(frame.water_profile.xy,ray.xz);
    if rise>0.0001 {
        path*=clamp(from_surface/rise,0.0,1.0);
    }else if rise< -0.0001 && from_surface<0.0 {
        path*=1.0-clamp(from_surface/rise,0.0,1.0);
    }
    let extinction=exp(-frame.immersion.rgb*path);
    let t=frame.climate.w;
    let q=point.xz*4.3;
    let band=sin(q.x+sin(q.y+t)+t)+cos(q.y*1.4+sin(q.x-t));
    let cell=(point.xz-frame.ground_patch.xy)*frame.ground_patch.z;
    let simulated=frame.ground_patch.w>0.0 && all(cell>=vec2<f32>(0.0)) && all(cell<=vec2<f32>(frame.ground_patch.w-1.0));
    let caustic=select(frame.water_light.x,0.0,simulated || water_depth<=0.0)*exp(-abs(band)*7.0)*exp(-0.23*max(0.0,frame.water_tint.w-point.y));
    let water=light*(1.0+caustic*frame.sun_color.rgb)*extinction+frame.water_tint.rgb*(1.0-extinction);
    return mix(light,water,wet);
}
