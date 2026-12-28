// Preorder BVH in the scene lighting table. A hit returns the fallback
// radiance and the ray distance. Shadows stop at the first blocker.
fn world_query(base:u32,origin:vec3<f32>,dir:vec3<f32>,limit:f32,shadow:bool,glass:bool,excluded:u32)->vec4<f32> {
    var hit=vec4<f32>(0.0,0.0,0.0,limit);
    if glass {hit=vec4<f32>(1.0,1.0,1.0,limit);}
    if base==0u {return hit;}
    let inv=vec3<f32>(1.0)/select(dir,vec3<f32>(1e-10),abs(dir)<vec3<f32>(1e-10));
    let end=base+u32(bitcast<f32>(ltc_table[base].x));
    var at=base+1u;
    while at<end {
        let lo=bitcast<vec4<f32>>(ltc_table[at]);
        let hi=bitcast<vec4<f32>>(ltc_table[at+1u]);
        let a=(lo.xyz-origin)*inv;
        let b=(hi.xyz-origin)*inv;
        let l=min(a,b);
        let h=max(a,b);
        if max(max(l.x,l.y),max(l.z,0.0))>min(min(h.x,h.y),min(h.z,hit.w))+1e-5 {
            at=base+u32(lo.w);
            continue;
        }
        at+=2u;
        for(var i=0u;i<u32(hi.w);i++){
            let v=bitcast<vec4<f32>>(ltc_table[at]);
            let e=bitcast<vec4<f32>>(ltc_table[at+1u]);
            let f=bitcast<vec4<f32>>(ltc_table[at+2u]);
            let info=ltc_table[at+3u];
            let kind=bitcast<f32>(info.z);
            at+=4u;
            if glass!=(kind>0.0) {continue;}
            if shadow && v.w<0.0 {continue;}
            let p=cross(dir,f.xyz);
            let det=dot(e.xyz,p);
            if abs(det)<1e-8 {continue;}
            let t=origin-v.xyz;
            let u=dot(t,p)/det;
            if u<0.0 || u>1.0 {continue;}
            let q=cross(t,e.xyz);
            let w=dot(dir,q)/det;
            let d=dot(f.xyz,q)/det;
            if w>=0.0 && u+w<=1.0 && d>0.002 && d<hit.w {
                if glass {
                    let mask=u32(bitcast<f32>(info.w));
                    if mask==0u || (mask&(~excluded)&255u)!=0u {
                        hit=vec4<f32>(hit.rgb*vec3<f32>(v.w,e.w,f.w),hit.w);
                    }
                    continue;
                }
                if kind<0.0 {
                    let cell=min(7u,u32(u*8.0))+8u*min(7u,u32(w*8.0));
                    if (select(info.x,info.y,cell>=32u) & (1u<<(cell%32u)))==0u {continue;}
                }
                hit=vec4<f32>(select(v.w,-v.w-1.0,v.w<0.0),e.w,f.w,d);
                if shadow {return hit;}
            }
        }
    }
    return hit;
}

fn fire_table(base:u32,index:u32)->u32 {
    return base+u32(bitcast<f32>(ltc_table[base].y))+index*2048u;
}

fn world_trace(base:u32,origin:vec3<f32>,dir:vec3<f32>,limit:f32,shadow:bool)->vec4<f32>{
    return world_query(base,origin,dir,limit,shadow,false,0u);
}

fn pane_light(base:u32,origin:vec3<f32>,dir:vec3<f32>,limit:f32,excluded:u32)->vec3<f32>{
    if base==0u {return vec3<f32>(1.0);}
    return world_query(base,origin,dir,limit,false,true,excluded).rgb;
}
