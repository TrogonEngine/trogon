// The splat is a small oriented surface. Use the centre for illumination
// so an elongated projected footprint does not bend the captured normal.
fn splat_material(input:QuadOut)->vec3<f32>{
    let world=input.world;
    let n=normalize(input.frame_size.xyz);
    let eye=frame.camera_pos.xyz-world;
    let v=select(normalize(eye),vec3<f32>(frame.view[0].z,frame.view[1].z,frame.view[2].z),frame.proj[3].w!=0.0);
    let rough=clamp(input.lod,0.045,1.0);
    let diffuse=input.color.rgb;
    let f0=vec3<f32>(0.04);
    let nv=clamp(dot(n,v),0.0,1.0);
    let ab=textureSampleLevel(brdf_lut,clamp_sampler,vec2<f32>(nv,rough),0.0).rg;
    var layers:Layers;
    layers.recovered=recovered_specular(f0,ab);
    var light=textureSampleLevel(env_irradiance,clamp_sampler,n,0,0.0).rgb*diffuse;
    let reflected=textureSampleLevel(env_specular,clamp_sampler,2.0*dot(n,v)*n-v,0,rough*frame.env.z).rgb;
    light=(light+reflected*(f0*ab.x+ab.y)*(1.0+layers.recovered))*frame.env.x;
    let depth=-input.life.z;
    let spin=shadow_spin(input.clip.xy);
    let sun=-frame.sun_dir.xyz;
    if dot(n,sun)>0.0 {
        let radiance=frame.sun_color.rgb*sun_shadow(world,n,depth,spin);
        light+=shade(n,v,sun,radiance,diffuse,f0,rough,layers.recovered);
    }
#ifdef TROGON_LIGHT_EXTRAS
    let moon=-frame.moon_dir.xyz;
    if dot(n,moon)>0.0 {
        light+=shade(n,v,moon,moon_light(world,n,depth,spin),diffuse,f0,rough,layers.recovered);
    }
#endif
    return clustered_lighting(light,input.clip.xy,depth,world,n,v,diffuse,f0,rough,spin,vec4<f32>(0.0),layers);
}
