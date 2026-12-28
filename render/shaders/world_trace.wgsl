// The same filtered 128x128 tiles as the general ray path. RGB stores
// sqrt(linear) and alpha stays linear. Offsets here are in vec4 rows.
fn world_map(start:f32,uv:vec2<f32>,bounded:bool)->vec4<f32>{
    if start==0.0 {return vec4<f32>(1.0);}
    var st=fract(uv)*128.0-0.5;
    if bounded {st=clamp(uv*128.0-0.5,vec2<f32>(0.0),vec2<f32>(127.0));}
    let p=vec2<u32>(vec2<i32>(floor(st))+vec2<i32>(128));
    var color=vec4<f32>(0.0);
    for(var i=0u;i<4u;i++){
        let tap=vec2<u32>(i%2u,i/2u);
        let weight=1.0-abs(fract(st)-vec2<f32>(tap));
        let q=(p+tap)%128u;
        let c=unpack4x8unorm(ltc_table[u32(start)+q.y*32u+q.x/4u][q.x%4u]);
        color+=weight.x*weight.y*vec4<f32>(c.rgb*c.rgb,c.a);
    }
    return color;
}

// Preorder BVH in the scene lighting table. A hit returns the fallback
// radiance and the ray distance. Shadows stop at the first blocker.
fn world_trace(base:u32,origin:vec3<f32>,dir:vec3<f32>,limit:f32,shadow:bool)->vec4<f32> {
    return world_intersect(base,origin,dir,limit,shadow,shadow);
}

fn world_intersect(base:u32,origin:vec3<f32>,dir:vec3<f32>,limit:f32,shadow:bool,any_hit:bool)->vec4<f32> {
    var hit=vec4<f32>(0.0,0.0,0.0,limit);
    if base==0u {return hit;}
    let inv=vec3<f32>(1.0)/select(dir,vec3<f32>(1e-10),abs(dir)<vec3<f32>(1e-10));
    let end=base+u32(bitcast<f32>(ltc_table[base].x));
    var at=base+u32(bitcast<f32>(ltc_table[base].z));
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
            at+=3u;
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
                // Nonnegative blue is an inline constant. Negative
                // values select a mapped (-1) or masked (-2) surface.
                if f.w>=0.0 {
                    hit=vec4<f32>(select(v.w,-v.w-1.0,v.w<0.0),e.w,f.w,d);
                    if any_hit {return hit;}
                    continue;
                }
                if shadow && f.w==-1.0 {
                    hit.w=d;
                    if any_hit {return hit;}
                    continue;
                }
                let header=base+u32(abs(v.w));
                let tint=bitcast<vec4<f32>>(ltc_table[header]);
                let maps=bitcast<vec4<f32>>(ltc_table[header+2u]);
                var uv=vec4<f32>(0.0);
                if e.w>0.0 {
                    let start=base+u32(e.w);
                    if maps.x<0.0 {
                        // No tile holds this cutout. The first row has a
                        // mask of 8x8 cells in place of the base UV.
                        let cell=vec2<u32>(vec2<f32>(u,w)*7.999);
                        if ((ltc_table[start][cell.y/4u]>>(8u*(cell.y%4u)+cell.x))&1u)==0u {continue;}
                    }
                    uv=bitcast<vec4<f32>>(ltc_table[start])*(1.0-u-w)
                        +bitcast<vec4<f32>>(ltc_table[start+1u])*u
                        +bitcast<vec4<f32>>(ltc_table[start+2u])*w;
                }
                let albedo=world_map(max(maps.x,0.0),uv.xy,maps.w>0.0);
                if albedo.a*maps.z<tint.w {continue;}
                var color=tint.rgb*albedo.rgb;
                if !shadow {
                    let glow=bitcast<vec4<f32>>(ltc_table[header+1u]);
                    if glow.w>=0.0 {
                        let normal=normalize(cross(e.xyz,f.xyz))*sign(det);
                        let sun=max(0.0,dot(normal,-frame.sun_dir.xyz))*frame.sun_color.rgb*0.318309886;
                        color=color*(vec3<f32>(glow.w)+sun)+glow.rgb*world_map(maps.y,uv.zw,false).rgb;
                    }
                }
                hit=vec4<f32>(color,d);
                if any_hit {return hit;}
            }
        }
    }
    return hit;
}

fn fire_table(base:u32,index:u32)->u32 {
    return base+u32(bitcast<f32>(ltc_table[base].y))+index*2048u;
}
