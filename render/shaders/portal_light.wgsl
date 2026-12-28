// Unfold a single linked aperture into the emitter's space. A rigid
// transform preserves distances and solid angles. Route zero is local.
struct LampRoute {
    pos:vec3<f32>,
    rotation:mat3x3<f32>,
    tint:vec3<f32>,
    index:u32,
};

fn lamp_route(i:u32,p:vec3<f32>)->LampRoute {
    if i==0u {
        let unit=mat3x3<f32>(vec3<f32>(1,0,0),vec3<f32>(0,1,0),vec3<f32>(0,0,1));
        return LampRoute(p,unit,vec3<f32>(1.0),0u);
    }
    let transform=frame.openings[i-1u].transfer;
    let rotation=mat3x3<f32>(transform[0].xyz,transform[1].xyz,transform[2].xyz);
    return LampRoute((transform*vec4<f32>(p,1.0)).xyz,rotation,frame.openings[i-1u].tint.rgb,i);
}

// The sun and the moon have no record in the light list.
fn route_shadows(k:u32)->bool {
    if k==0xffffffffu {return (frame.light_extra.y & 256u)!=0u;}
    if k==0xfffffffeu {return (frame.light_extra.z & 256u)!=0u;}
    return light_shadows(k);
}

// A linked light has two independent shadow segments. Clip to the aperture
// even for a light that is configured not to cast shadows. Share a single
// traversal site so the direct DXIL backend can inline the integrator.
// Another opening on the way takes the light, as it takes a camera ray. Of
// two openings in one place only the first counts, as in ray_opening.
fn lamp_filter(route:LampRoute, start:vec3<f32>, toward:vec3<f32>, reach:f32,
               nm:f32, basis:vec3<f32>, pairs:RefPairs,k:u32)->vec3<f32> {
    let linked=route.index!=0u;
    var through=select(vec3<f32>(1.0),ref_spectrum(route.tint,basis),linked);
    var local=toward;
    var extent=reach;
    if linked {
        local=transpose(route.rotation)*toward;
        extent=aperture_distance(route.index-1u,start,local,reach);
        if extent==0.0 {return vec3<f32>(0.0);}
        for(var i=0u;i<route.index-1u;i++){
            if aperture_distance(i,start,local,extent*1.00001+0.0005)!=0.0 {return vec3<f32>(0.0);}
        }
    }
    let shadows=route_shadows(k);
    for(var leg=0u;leg<select(1u,2u,linked);leg++){
        let origin=select(start,route.pos+toward*(extent+0.0005),leg!=0u);
        let dir=select(local,toward,leg!=0u);
        let distance=select(extent-select(0.0,0.0005,linked),reach-extent-0.0005,leg!=0u);
        if opening_between(origin,dir,distance) {return vec3<f32>(0.0);}
        if shadows {through*=ref_light_visibility(origin,dir,distance,nm,basis,pairs,k);}
        if !any(through>vec3<f32>(0.0)) {break;}
    }
    return through;
}
