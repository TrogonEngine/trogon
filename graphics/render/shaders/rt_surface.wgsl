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

// What a surface reflects and emits at a hit, with its surface decals.
struct RayPaint {
    base:vec3<f32>, metal:f32, glow:vec3<f32>, rough:f32, normal:vec3<f32>, occlusion:f32,
};

fn ray_row(i:u32)->vec4<f32>{
    return bitcast<vec4<f32>>(vec4<u32>(rt_coverage[i],rt_coverage[i+1u],rt_coverage[i+2u],rt_coverage[i+3u]));
}

// A map of a decal, inside its region: the texels around that belong to
// others. Decals never have neural maps.
fn decal_texel(header:u32,field:u32,uv:vec2<f32>,region:vec4<f32>)->vec4<f32>{
    var start=0u;
    if header!=0u {start=rt_coverage[header+field];}
    if start==0u {return select(vec4<f32>(1.0),vec4<f32>(0.5,0.5,1.0,1.0),field==10u);}
    let inset=min(vec2<f32>(0.5/128.0),region.zw*0.5);
    let st=(region.xy+clamp(uv*region.zw,inset,region.zw-inset))*128.0-0.5;
    var color=vec4<f32>(0.0);
    for(var i=0u;i<4u;i++){
        let d=vec2<f32>(f32(i%2u),f32(i/2u));
        let w=1.0-abs(fract(st)-d);
        let q=vec2<u32>(clamp(floor(st)+d,vec2<f32>(0.0),vec2<f32>(127.0)));
        let v=unpack4x8unorm(rt_coverage[start+q.y*128u+q.x]);
        color+=w.x*w.y*vec4<f32>(v.rgb*v.rgb,v.a);
    }
    return color;
}

// The same blend as in lit.wgsl, from the boxes rayCoverage.packDecals
// wrote. mesh is hit_normal at p, on either side. n is the shading normal, on
// the side of v, which points to where the ray comes from. maps needs the
// channels that the caller uses.
fn ray_paint(hit:Hit,p:vec3<f32>,mesh:vec3<f32>,n:vec3<f32>,v:vec3<f32>,maps:RayMaps)->RayPaint{
    let m=rt_instances[hit.inst];
    var out=RayPaint(m.albedo.rgb*surface_color(hit).rgb*maps.base,clamp(m.emission.w*maps.mr.b,0.0,1.0),
        m.emission.rgb*maps.glow,take_surface(m.albedo.w)*maps.mr.g,n,maps.occlusion);
    if frame.ray_decals==0u || m.offsets.w==0u {return out;}
    let receiver=(rt_coverage[m.offsets.w+6u]>>8u)&3u;
    if receiver==0u {return out;}
    let side=select(mesh,-mesh,dot(mesh,n)<0.0);
    let at=vec4<f32>(p,1.0);
    let count=rt_coverage[frame.ray_decals];
    // The rows of the box: region, factors, glow, the three rows of its
    // inverse, tint and parameters. One place in the code reads them, and one
    // the maps, since some targets have a limit for the inlined program.
    var box:array<vec4<f32>,8>;
    var maps_at:array<vec4<f32>,5>;
    for(var i=0u;i<count;i++){
        let row=frame.ray_decals+2u+33u*i;
        for(var j=0u;j<8u;j++){box[j]=ray_row(row+4u*j);}
        let local=vec3<f32>(dot(box[3],at),dot(box[4],at),dot(box[5],at));
        if any(abs(local)>vec3<f32>(0.5)) {continue;}
        let params=box[7];
        if receiver==2u && params.z>0.5 {continue;}
        let fade=clamp((dot(side,normalize(box[5].xyz))-params.x)*params.y,0.0,1.0);
        if fade<=0.0 {continue;}
        let header=rt_coverage[row-1u];
        let uv=vec2<f32>(0.5+local.x,0.5-local.y);
        // Base, emission, metallic and roughness, normal, occlusion.
        for(var j=0u;j<5u;j++){maps_at[j]=decal_texel(header,7u+j,uv,box[0]);}
        let paint=box[6]*maps_at[0];
        let weight=fade*clamp(paint.a,0.0,1.0);
        if weight<=0.0 {continue;}
        let factors=box[1];
        let glow=box[2];
        // One bit a channel, as DecalChannels has them.
        let channels=u32(params.w);
        let base=select(0.0,weight,(channels&1u)!=0u);
        let metal=select(0.0,weight,(channels&4u)!=0u);
        let rough=select(0.0,weight,(channels&8u)!=0u);
        let occlusion=select(0.0,weight,(channels&16u)!=0u);
        let light=select(0.0,weight,(channels&32u)!=0u);
        out.base=mix(out.base,paint.rgb,base);
        out.metal=mix(out.metal,clamp(factors.x*maps_at[2].b,0.0,1.0),metal);
        out.rough=mix(out.rough,clamp(factors.y*maps_at[2].g,0.045,1.0),rough);
        out.occlusion=mix(out.occlusion,mix(1.0,maps_at[4].r,factors.w),occlusion);
        out.glow=mix(out.glow,glow.rgb*maps_at[1].rgb,light);
        if (channels&2u)==0u {continue;}
        var tn=2.0*maps_at[3].xyz-1.0;
        if glow.w>0.5 {tn.z=sqrt(max(0.0,1.0-dot(tn.xy,tn.xy)));}
        let right=normalize(box[3].xyz);
        let tangent=right-side*dot(side,right);
        if dot(tangent,tangent)<=0.00001 {continue;}
        let axis=normalize(tangent);
        let up=cross(side,axis)*sign(dot(cross(side,axis),box[4].xyz));
        let result=mix(out.normal,normalize((axis*tn.x+up*tn.y)*factors.z+side*max(tn.z,0.05)),weight);
        if dot(result,result)>0.00001 {out.normal=normalize(result);}
        // No lobe is defined for a normal that turns away.
        let facing=dot(out.normal,v);
        if facing<0.02 {out.normal=normalize(out.normal+v*(0.02-facing));}
    }
    return out;
}
