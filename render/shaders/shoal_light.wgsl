// Four independent short waves. Sum their curvature tensors rather than
// drawing a line at every fold of the wave surface. Each component travels
// at its own dispersive phase velocity and has its own heading.
fn shoal_packet(q:vec2<f32>, t:f32, dx:vec4<f32>, dz:vec4<f32>, k:vec4<f32>, phase:vec4<f32>) -> vec3<f32> {
    let travel = k*(q.x*dx+q.y*dz) - sqrt(9.81*k)*t;
    let curve = cos(travel+phase);
    return vec3<f32>(dot(curve,dx*dx),dot(curve,dz*dz),dot(curve,dx*dz));
}

// Project a shallow receiver towards the solar disc through the interface.
// Longer ripples advect the footprint of the short waves. Concentrations
// develop and disperse locally rather than translating a fixed texture.
fn shoal_light(point:vec3<f32>, light:vec3<f32>, distance:f32) -> f32 {
    let depth=frame.water_tint.w-point.y;
    if depth<=0.0 || depth>=1.65 || light.y<=0.0 || frame.water_light.x<=0.0 || distance>=27.0 {
        return 1.0;
    }
    let ray=refract(-light,vec3<f32>(0.0,1.0,0.0),0.7502);
    let path=depth/max(0.5,-ray.y);
    let p=point.xz-ray.xz*path;
    let wind=frame.wind.xy;
    let dir=wind*inverseSqrt(max(0.0001,dot(wind,wind)));
    let shore=select(vec2<f32>(0.0,1.0),dir,dot(wind,wind)>0.01);
    let q=vec2<f32>(dot(p,vec2<f32>(shore.y,-shore.x)),dot(p,shore));
    let seconds=frame.climate.w;
    let swell=sin(vec3<f32>(dot(q,vec2<f32>(0.54,1.71)),dot(q,vec2<f32>(-1.65,1.31)),
                  dot(q,vec2<f32>(2.31,0.59)))-seconds*vec3<f32>(1.31,1.78,1.65));
    let uv=q+path*(swell.xy*0.032+swell.zz*vec2<f32>(0.041,-0.017));
    let t=seconds*0.41;
    var h=vec3<f32>(0.0);
    // Fine crests crossing the prevailing swell, sampled in metres.
    h+=0.188*shoal_packet(uv,t,vec4<f32>(-0.6561,0.2756,0.8988,-0.1219),vec4<f32>(0.7547,0.9613,0.4384,0.9925),
        vec4<f32>(11.2,12.84,15.73,9.89),vec4<f32>(0.73,5.47,3.67,1.43));
    h+=0.178*shoal_packet(uv,t,vec4<f32>(0.9816,-0.4067,-0.9877,0.6293),vec4<f32>(0.1908,0.9135,0.1564,0.7771),
        vec4<f32>(19.26,23.78,16.43,18.17),vec4<f32>(4.71,3.29,0.18,5.23));
    h+=0.141*shoal_packet(uv,t,vec4<f32>(0.1392,0.7771,-0.7986,0.848),vec4<f32>(0.9903,0.6293,0.6018,-0.5299),
        vec4<f32>(27.71,12.23,31.27,21.46),vec4<f32>(2.69,1.76,5.87,3.82));
    h+=0.154*shoal_packet(uv,t,vec4<f32>(-0.9135,0.5299,-0.2756,0.9336),vec4<f32>(-0.4067,0.848,0.9613,0.3584),
        vec4<f32>(15.64,34.24,17.09,25.81),vec4<f32>(1.53,3.92,2.15,0.39));
    h+=0.131*shoal_packet(uv,t,vec4<f32>(0.3907,-0.9455,0.9455,-0.5878),vec4<f32>(0.9205,0.3256,-0.3256,0.809),
        vec4<f32>(24.12,39.15,29.09,37.28),vec4<f32>(4.06,5.93,2.57,3.14));
    h+=0.122*shoal_packet(uv,t,vec4<f32>(-0.225,0.8387,-0.848,0.9986),vec4<f32>(0.9744,0.5446,0.5299,0.0523),
        vec4<f32>(8.19,43.36,21.34,13.79),vec4<f32>(5.75,0.83,1.17,4.37));
    // The greatest principal curvature predicts local convergence. Use a
    // finite lobe instead of a singular inverse area, so glints break up
    // into patches and fade smoothly as the capillary waves spread out.
    let radius=length(vec2<f32>(0.5*(h.x-h.y),h.z));
    let peak=0.5*(h.x+h.y)+radius;
    let compression=peak*(0.81+0.24*min(1.0,path));
    let concentrated=smoothstep(0.30,0.85,compression);
    let light_pool=concentrated*concentrated*(0.81+0.19*swell.z);
    let gain=smoothstep(0.025,0.20,depth)*(1.0-smoothstep(0.44,1.62,path))*
             (1.0-smoothstep(8.0,27.0,distance))*smoothstep(0.02,0.28,light.y);
    return 1.0+clamp(frame.water_light.x,0.0,1.0)*gain*(1.78*light_pool-0.15);
}
