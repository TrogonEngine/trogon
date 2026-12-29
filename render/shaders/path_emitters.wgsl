// Finite light surfaces for camera, glass and glossy rays. The light
// buffer already stores the two half-extents and radiance (encodeLight).
struct LampHit {
    t: f32,
    index: u32,
    n: vec3<f32>,
};

// The tube's extent includes both hemispheres. Test the side and the
// exterior half of each cap, including rays that start inside the tube.
fn path_capsule(origin:vec3<f32>, d:vec3<f32>, side:vec4<f32>, reach:f32)->vec4<f32>{
    let axis=normalize(side.xyz);
    let extent=max(length(side.xyz)-side.w,0.0);
    let u=dot(d,axis);
    let v=dot(origin,axis);
    var best=vec4<f32>(0.0,0.0,0.0,reach);
    for(var j=0u;j<3u;j++){
        let end=select(-extent,extent,j==2u);
        let o=origin-axis*select(end,v,j==0u);
        let ray=select(d,d-axis*u,j==0u);
        let a=dot(ray,ray);
        let b=dot(ray,o);
        let c=dot(o,o)-side.w*side.w;
        let disc=b*b-a*c;
        if a<=1e-10 || disc<0.0 {continue;}
        for(var i=0u;i<2u;i++){
            let t=(-b+select(-1.0,1.0,i==1u)*sqrt(disc))/a;
            if t<=0.00001 || t>=best.w {continue;}
            let z=v+t*u;
            if (j==0u && abs(z)>extent) || (j==1u && z > -extent) || (j==2u && z<extent) {continue;}
            best=vec4<f32>(normalize(o+ray*t),t);
        }
    }
    return best;
}

fn path_lamp_hit(o:vec3<f32>,d:vec3<f32>,reach:f32,count:u32)->LampHit{
    var best=LampHit(reach,0xffffffffu,vec3<f32>(0.0));
    for(var k=0u;k<count;k++){
        let light=rt_lights[k];
        let face=light.direction_type;
        if face.w<1.5 || !any(light.color_shadow.rgb>vec3<f32>(0.0)) {continue;}
        let side=light.cone;
        let diff=o-light.position_range.xyz;
        if is_tube(face.w) {
            let h=path_capsule(diff,d,side,best.t);
            if h.w<best.t {best=LampHit(h.w,k,h.xyz);}
            continue;
        }
        let kind=u32(face.w+0.5);
        let rate=dot(d,face.xyz);
        if abs(rate)<1e-7 || (rate>0.0 && (kind&1u)==0u) {continue;}
        let t=-dot(diff,face.xyz)/rate;
        if t<=0.00001 || t>=best.t {continue;}
        let at=diff+d*t;
        let u=dot(at,side.xyz)/dot(side.xyz,side.xyz);
        let v=dot(at,cross(face.xyz,normalize(side.xyz)))/side.w;
        if select(max(abs(u),abs(v)),u*u+v*v,kind>=4u)>1.0 {continue;}
        best=LampHit(t,k,select(face.xyz,-face.xyz,rate>0.0));
    }
    return best;
}

fn path_lamp_color(hit:LampHit,o:vec3<f32>,d:vec3<f32>)->vec3<f32>{
    return rt_lights[hit.index].color_shadow.rgb*ray_projection(hit.index,o+d*hit.t);
}

// For sufficiently sharp reflections, the continuation ray owns the
// area specular lobe. Diffuse and rough specular retain their analytic
// integral. At the final bounce there will be no continuation ray.
fn path_filter_lamp(k:u32,p:vec3<f32>,light:PathReflected,sharp:bool)->PathReflected{
    var part=path_projected(k,p,light);
    if sharp && rt_lights[k].direction_type.w>=1.5 {part.specular=vec3<f32>(0.0);}
    return part;
}

fn path_shade_lamp(k:u32,p:vec3<f32>,s:PathLobes,sharp:bool)->PathReflected{
    return path_filter_lamp(k,p,path_local(k,p,s),sharp);
}
