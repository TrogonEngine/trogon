// Intersect the nearest one-sided opening before the next surface.
// Openings consume geometric distance but no scattering event.
struct RayLeg {
    start:vec3<f32>,
    direction:vec3<f32>,
    gain:vec3<f32>,
    distance:f32,
    backing:vec3<f32>,
};

fn aperture_distance(i:u32,origin:vec3<f32>,dir:vec3<f32>,limit:f32)->f32{
    let plane=frame.openings[i].plane;
    let slope=dot(plane.xyz,dir);
    if slope>=-1e-6 {return 0.0;}
    let d=-dot(plane,vec4<f32>(origin,1.0))/slope;
    if d<0.0002 || d>=limit {return 0.0;}
    let p=vec4<f32>(origin+d*dir,1.0);
    let uv=vec2<f32>(dot(p,frame.openings[i].across),dot(p,frame.openings[i].upright));
    let round=(u32(frame.openings[i].tint.w)&1u)==0u;
    if any(abs(uv)>vec2<f32>(1.0)) || (round && dot(uv,uv)>1.0){return 0.0;}
    return d;
}

// Whether a ray would leave through an opening before the limit. Light on
// the straight way there comes from another place, or not at all.
fn opening_between(origin:vec3<f32>,dir:vec3<f32>,limit:f32)->bool{
    for(var i=0u;i<16u && frame.openings[i].tint.w!=0.0;i++){
        if aperture_distance(i,origin,dir,limit)!=0.0 {return true;}
    }
    return false;
}

fn ray_opening(origin:vec3<f32>,dir:vec3<f32>,limit:f32,sample_uv:vec2<f32>)->RayLeg{
    var leg=RayLeg(origin,dir,vec3<f32>(1.0),0.0,vec3<f32>(0.0));
    var best=limit+0.0001;
    var found=16u;
    for(var i=0u;i<16u;i++){
        let kind=frame.openings[i].tint.w;
        if kind==0.0 {break;}
        let d=aperture_distance(i,origin,dir,best);
        if d==0.0 {continue;}
        found=i;
        best=d;
    }
    if found==16u{return leg;}
    let sheet=frame.openings[found];
    let opts=sheet.optics;
    let facing=clamp(-dot(dir,sheet.plane.xyz),0.0,1.0);
    let share=opts.x+(1.0-opts.x)*pow(1.0-facing,5.0);
    leg.gain=sheet.tint.rgb*share;
    leg.backing=sheet.backing.rgb*(1.0-share);
    var point=origin+best*dir;
    var aim=dir;
    if opts.z>0.0 && sheet.backing.w>0.0 {
        let tile=rt_coverage[u32(sheet.backing.w)+10u];
        if tile!=0u {
            let p=vec4<f32>(point,1.0);
            let scale=vec2<f32>(length(sheet.across.xyz),length(sheet.upright.xyz));
            let metres=vec2<f32>(dot(sheet.across,p),-dot(sheet.upright,p))*opts.w/scale;
            let bend=(ray_texture(tile,metres,false).xy*2.0-vec2<f32>(1.0))*opts.z;
            point+=sheet.across.xyz*(bend.x/scale.x)+sheet.upright.xyz*(bend.y/scale.y);
            aim=normalize(point-origin);
        }
    }
    leg.direction=normalize((sheet.transfer*vec4<f32>(aim,0.0)).xyz);
    if opts.y>0.0 && sample_uv.x>0.0 {
        leg.direction=cone_dir(leg.direction,opts.y,sample_uv);
    }
    leg.start=(sheet.transfer*vec4<f32>(point,1.0)).xyz+leg.direction*0.001;
    leg.distance=best;
    return leg;
}

struct TransportHit{
    leg:RayLeg,
    surface:Hit,
};

fn transport_primary(start:vec3<f32>,dir:vec3<f32>,sample_uv:vec2<f32>)->TransportHit{
    var leg=RayLeg(start,dir,vec3<f32>(1.0),0.0,vec3<f32>(0.0));
    for(var hop=0u;hop<=4u;hop++){
        let h=primary_hit(leg.start,leg.direction,RT_FAR);
        let next=ray_opening(leg.start,leg.direction,h.t,sample_uv);
        if next.distance==0.0 || hop==4u{return TransportHit(leg,h);}
        leg=RayLeg(next.start,next.direction,leg.gain*next.gain,leg.distance+next.distance,leg.backing+leg.gain*next.backing);
    }
    return TransportHit(leg,Hit(RT_FAR,0u,0u,false,vec2<f32>(0.0)));
}
