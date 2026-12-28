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
    // The packed detail atlas holds normal XY and roughness in RGB and metal,
    // which has no square root, in alpha. Each map keeps its own UV set.
    let flags = rt_coverage[header+6u];
    let packed_detail = (flags&1024u)!=0u && (field==9u || field==10u);
    let color = ray_texture(start,uv,(field==7u || packed_detail) && (flags&0x80000000u)!=0u);
    if packed_detail && field==9u { return vec3<f32>(1.0,color.zw); }
    return color.rgb;
}

// Share the inference call site across channels. Some shader targets
// inline every call into the entry point, including each ray bounce.
struct RayMaps {
    base:vec3<f32>, mr:vec3<f32>, glow:vec3<f32>, occlusion:f32, normal_xy:vec2<f32>,
};
fn ray_maps(h:Hit,mask:u32)->RayMaps{
    let one=vec3<f32>(1.0);
    var maps=RayMaps(one,one,one,1.0,vec2<f32>(0.5));
    if rt_instances[h.inst].offsets.w==0u {return maps;}
    for(var i=0u;i<5u;i++){
        let bit=1u<<i;
        if (bit&mask)==0u {continue;}
        let field=select(select(i+8u,7u,i==0u),8u,i==4u);
        let color=ray_map(h,field,bit);
        if i==0u {maps.base=color;}
        if i==1u {maps.mr=color;}
        if i==2u {maps.normal_xy=color.xy;}
        if i==3u {maps.occlusion=color.r;}
        if i==4u {maps.glow=color;}
    }
    return maps;
}

fn ray_texture(start:u32,uv:vec2<f32>,clamped:bool)->vec4<f32>{
    let neural=(start&0x80000000u)!=0u;
    let model=start&0x7fffffffu;
    var size=vec2<u32>(128u);
    if neural {size=vec2<u32>(model_word(model+1u),model_word(model+2u));}
    var st=fract(uv)*vec2<f32>(size)-0.5;
    if clamped {
        st=clamp(uv*128.0-0.5,vec2<f32>(0.0),vec2<f32>(127.0));
    }
    let p=vec2<u32>(vec2<i32>(floor(st))+vec2<i32>(size));
    var color=vec4<f32>(0.0);
    for(var i=0u;i<4u;i++){
        let d=vec2<u32>(i%2u,i/2u);
        let w=1.0-abs(fract(st)-vec2<f32>(d));
        let q=(p+d)%size;
        var c:vec4<f32>;
        if neural {
            c=neural_texel(model,model+133u,(size.x+3u)/4u,q);
        }else{
            let v=unpack4x8unorm(rt_coverage[start+q.y*128u+q.x]);
            c=vec4<f32>(v.rgb*v.rgb,v.a);
        }
        color+=w.x*w.y*c;
    }
    return color;
}
