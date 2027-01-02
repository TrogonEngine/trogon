fn fog_map(slot:u32,p:vec3<f32>)->f32 {
    var clip: vec4<f32>;
    let size = frame.cluster.w;
    if size > 0.0 {
        clip = fog_pages.faces[slot].matrix*vec4<f32>(p,1.0);
    } else {
        clip = frame.slots[slot]*vec4<f32>(p,1.0);
    }
    if clip.w<=0.0 {return 1.0;}
    let q=clip.xyz/clip.w;
    let uv=q.xy*vec2<f32>(0.5,-0.5)+0.5;
    if any(abs(q.xy)>vec2<f32>(1.0)) || q.z<=0.0 || q.z>=1.0 {return 1.0;}
    if size > 0.0 {
        let ids = fog_pages.faces[slot].pages;
        let quadrant = select(vec2<u32>(0u),vec2<u32>(1u),uv >= vec2<f32>(0.5));
        let row = select(ids.xy,ids.zw,quadrant.y==1u);
        let page = select(row.x,row.y,quadrant.x==1u);
        if page==0u {return 1.0;}
        let index = page-1u;
        let origin = vec2<f32>(f32(index&1u),f32((index>>1u)&1u))*size;
        var local = uv;
        if ids.x==0u || ids.x!=ids.y {
            let border = min(11.0,floor(size/8.0));
            local = (uv*2.0-vec2<f32>(quadrant)-0.5)*(1.0-2.0*border/size)+0.5;
        }
        let at = origin + clamp(local*size,vec2<f32>(0.5),vec2<f32>(size-0.5));
        return textureSampleCompareLevel(fog_shadows,fog_compare,at*frame.shadow.x,i32(frame.counts.w+(index>>2u)),q.z+frame.shadow.w);
    }
    return textureSampleCompareLevel(fog_shadows,fog_compare,uv,i32(frame.counts.w+slot),q.z+frame.shadow.w);
}
