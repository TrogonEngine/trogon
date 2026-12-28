// Intersect the nearest one-sided opening before the next surface.
// Openings consume geometric distance but no scattering event.
struct RayLeg {
    start:vec3<f32>,
    direction:vec3<f32>,
    gain:vec3<f32>,
    distance:f32,
};

struct RayWindow {
    index:u32,
    distance:f32,
};
fn ray_window(origin:vec3<f32>,dir:vec3<f32>,limit:f32)->RayWindow{
    var best=limit+0.0001;
    var found=16u;
    for(var i=0u;i<16u;i++){
        let kind=frame.openings[i].tint.w;
        if kind==0.0 {break;}
        let plane=frame.openings[i].plane;
        let slope=dot(plane.xyz,dir);
        if slope>=-1e-6 {continue;}
        let d=-dot(plane,vec4<f32>(origin,1.0))/slope;
        if d<0.0002 || d>=best {continue;}
        let p=vec4<f32>(origin+d*dir,1.0);
        let uv=vec2<f32>(dot(p,frame.openings[i].across),dot(p,frame.openings[i].upright));
        if any(abs(uv)>vec2<f32>(1.0)) || (kind>1.5 && dot(uv,uv)>1.0){continue;}
        found=i;
        best=d;
    }
    return RayWindow(found,best);
}

fn ray_opening(origin:vec3<f32>,dir:vec3<f32>,limit:f32)->RayLeg{
    var leg=RayLeg(origin,dir,vec3<f32>(1.0),0.0);
    let opening=ray_window(origin,dir,limit);
    let found=opening.index;
    let best=opening.distance;
    if found==16u{return leg;}
    let m=frame.openings[found].transfer;
    leg.direction=normalize((m*vec4<f32>(dir,0.0)).xyz);
    leg.start=(m*vec4<f32>(origin+best*dir,1.0)).xyz+leg.direction*0.001;
    leg.gain=frame.openings[found].tint.rgb;
    leg.distance=best;
    return leg;
}

struct TransportHit{
    leg:RayLeg,
    surface:Hit,
};

fn transport_primary(start:vec3<f32>,dir:vec3<f32>)->TransportHit{
    var leg=RayLeg(start,dir,vec3<f32>(1.0),0.0);
    for(var hop=0u;hop<=4u;hop++){
        let h=primary_hit(leg.start,leg.direction,RT_FAR);
        let next=ray_opening(leg.start,leg.direction,h.t);
        if next.distance==0.0 || hop==4u{return TransportHit(leg,h);}
        leg=RayLeg(next.start,next.direction,leg.gain*next.gain,leg.distance+next.distance);
    }
    return TransportHit(leg,Hit(RT_FAR,0u,0u,false,vec2<f32>(0.0)));
}
