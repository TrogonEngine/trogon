// Word offsets within a material header match rayCoverage.pack. A missing
// second UV set falls back to the first, just as in the raster vertex shader.
fn surface_uv(h: Hit, header: u32, mask: u32) -> vec2<f32> {
    let extra = rt_coverage[header + 5u];
    let second = extra != 0u && (rt_coverage[header + 6u] & mask) != 0u;
    let coords = select(rt_coverage[header + 1u], extra, second);
    if (coords == 0u) { return vec2<f32>(0.0); }
    let stride = select(2u, 6u, second);
    let k = coords + (h.tri - rt_instances[h.inst].offsets.y) * 3u * stride;
    return corner_uv(k) * (1.0 - h.uv.x - h.uv.y) + corner_uv(k + stride) * h.uv.x + corner_uv(k + 2u * stride) * h.uv.y;
}

fn ray_corner_color(i: u32) -> vec4<f32> {
    return vec4<f32>(corner_uv(i), corner_uv(i+2u));
}

fn surface_color(h: Hit) -> vec4<f32> {
    let offsets = rt_instances[h.inst].offsets;
    if (offsets.w == 0u) { return vec4<f32>(1.0); }
    let extra = rt_coverage[offsets.w + 5u];
    if (extra == 0u) { return vec4<f32>(1.0); }
    let i = extra + (h.tri - offsets.y) * 18u + 2u;
    return ray_corner_color(i) * (1.0 - h.uv.x - h.uv.y) + ray_corner_color(i+6u) * h.uv.x + ray_corner_color(i+12u) * h.uv.y;
}

fn ray_map(h: Hit, field: u32, mask: u32) -> vec3<f32> {
    let header = rt_instances[h.inst].offsets.w;
    if (header == 0u) { return vec3<f32>(1.0); }
    let start = rt_coverage[header+field];
    if (start == 0u) { return vec3<f32>(1.0); }
    let uv = surface_uv(h, header, mask);
    let neural=(start&0x80000000u)!=0u;
    let model=start&0x7fffffffu;
    var size=vec2<u32>(128u);
    if neural {size=vec2<u32>(rt_coverage[model+1u],rt_coverage[model+2u]);}
    var st=fract(uv)*vec2<f32>(size)-0.5;
    let flags=rt_coverage[header+6u];
    let packed_detail=(flags&1024u)!=0u && (field==9u || field==10u);
    if ((field==7u || packed_detail) && (flags&0x80000000u)!=0u){
        st=clamp(uv*128.0-0.5,vec2<f32>(0.0),vec2<f32>(127.0));
    }
    let p=vec2<u32>(vec2<i32>(floor(st))+vec2<i32>(size));
    var color=vec3<f32>(0.0);
    for(var i=0u;i<4u;i++){
        let d=vec2<u32>(i%2u,i/2u);
        let w=1.0-abs(fract(st)-vec2<f32>(d));
        let q=(p+d)%size;
        var c:vec3<f32>;
        if neural {
            c=neural_texel(model,model+133u,(size.x+3u)/4u,q).rgb;
        }else{
            let v=unpack4x8unorm(rt_coverage[start+q.y*128u+q.x]);
            c=v.rgb*v.rgb;
            // The atlas packs normal XY and roughness into sqrt-encoded
            // RGB. Metallic remains linear in alpha. Each map uses its UVs.
            if packed_detail && field==9u { c=vec3<f32>(1.0,c.z,v.w); }
        }
        color+=w.x*w.y*c;
    }
    return color;
}

// Projectors share the existing 128x128 ray texture tiles. The fourth
// component carries linear coverage, while RGB stores sqrt(linear).
fn projection_texel(header:u32, field:u32, uv:vec2<f32>) -> vec4<f32> {
    if header==0u {return vec4<f32>(1.0);}
    let start=rt_coverage[header+field];
    if start==0u {
        if field==10u {return vec4<f32>(0.5,0.5,1.0,1.0);}
        return vec4<f32>(1.0);
    }
    let st=clamp(uv*128.0-0.5,vec2<f32>(0.0),vec2<f32>(127.0));
    var c=vec4<f32>(0.0);
    for(var i=0u;i<4u;i++){
        let d=vec2<u32>(i%2u,i/2u);
        let w=1.0-abs(fract(st)-vec2<f32>(d));
        let q=min(vec2<u32>(st)+d,vec2<u32>(127u));
        let v=unpack4x8unorm(rt_coverage[start+q.y*128u+q.x]);
        c+=w.x*w.y*vec4<f32>(v.rgb*v.rgb,v.a);
    }
    return c;
}
fn projection_row(i:u32)->vec4<f32>{
    return bitcast<vec4<f32>>(vec4<u32>(rt_coverage[i],rt_coverage[i+1u],rt_coverage[i+2u],rt_coverage[i+3u]));
}
struct RayPaint {
    base:vec3<f32>,
    glow:vec3<f32>,
    normal:vec3<f32>,
    metal:f32,
    rough:f32,
    ao:f32,
};
fn ray_paint(hit:Hit, pos:vec3<f32>, n:vec3<f32>) -> RayPaint {
    let m=rt_instances[hit.inst];
    let mr=ray_map(hit,9u,2u);
    var out=RayPaint(m.albedo.rgb*surface_color(hit).rgb*ray_map(hit,7u,1u),
        m.emission.rgb*ray_map(hit,8u,16u),n,clamp(m.emission.w*mr.b,0.0,1.0),
        take_surface(m.albedo.w)*mr.g,ray_map(hit,11u,8u).r);
    let base=frame.ray_decals;
    if base==0u || m.offsets.w==0u {return out;}
    let receiver=(rt_coverage[m.offsets.w+6u]>>8u)&3u;
    if receiver==0u {return out;}
    let at=vec4<f32>(pos,1.0);
    for(var i=0u;i<rt_coverage[base];i++){
        let row=base+2u+33u*i;
        let x=projection_row(row+12u);
        let y=projection_row(row+16u);
        let z=projection_row(row+20u);
        let local=vec3<f32>(dot(at,x),dot(at,y),dot(at,z));
        if any(abs(local)>vec3<f32>(0.5)) {continue;}
        let params=projection_row(row+28u);
        if receiver==2u && params.z>0.5 {continue;}
        let fade=clamp((dot(n,normalize(z.xyz))-params.x)*params.y,0.0,1.0);
        if fade<=0.0 {continue;}
        let region=projection_row(row);
        let uv=region.xy+region.zw*vec2<f32>(0.5+local.x,0.5-local.y);
        let header=rt_coverage[row-1u];
        let paint=projection_row(row+24u)*projection_texel(header,7u,uv);
        let weight=fade*clamp(paint.a,0.0,1.0);
        let channels=u32(params.w);
        let glow=projection_row(row+8u);
        let factors=projection_row(row+4u);
        if (channels&1u)!=0u {out.base=mix(out.base,paint.rgb,weight);}
        if (channels&2u)!=0u && header!=0u {
            var tn=2.0*projection_texel(header,10u,uv).xyz-1.0;
            if glow.w>0.5 {tn.z=sqrt(max(0.0,1.0-dot(tn.xy,tn.xy)));}
            let tangent=x.xyz-dot(x.xyz,n)*n;
            if dot(tangent,tangent)>0.00001 {
                let axis=normalize(tangent);
                let up=cross(n,axis)*sign(dot(cross(n,axis),y.xyz));
                let target_n=normalize((axis*tn.x+up*tn.y)*factors.z+n*max(tn.z,0.05));
                out.normal=normalize(mix(out.normal,target_n,weight));
            }
        }
        if (channels&12u)!=0u {
            let detail=projection_texel(header,9u,uv);
            if (channels&4u)!=0u {out.metal=mix(out.metal,clamp(factors.x*detail.b,0.0,1.0),weight);}
            if (channels&8u)!=0u {out.rough=mix(out.rough,clamp(factors.y*detail.g,0.045,1.0),weight);}
        }
        if (channels&16u)!=0u {out.ao=mix(out.ao,mix(1.0,projection_texel(header,11u,uv).r,factors.w),weight);}
        if (channels&32u)!=0u {out.glow=mix(out.glow,glow.rgb*projection_texel(header,8u,uv).rgb,weight);}
    }
    return out;
}
