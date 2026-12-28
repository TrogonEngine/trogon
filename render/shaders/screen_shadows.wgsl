// Ambient occlusion and independent solar and lunar contact shadows.
fn screen_shadows(pos: vec2<f32>) -> vec3<f32> {
    if (frame.env.w < 0.5) {
        return vec3<f32>(1.0);
    }
    let moon=frame.soft.y>0.0 && frame.moon_dir.w>0.0;
    if moon && frame.sun_dir.w>0.0 {
        // Interpolating bytes would mix contacts between lights. Decode
        // before filtering and stay inside the active view in a bucket.
        var sum=vec3<f32>(0.0);
        for(var i=0;i<4;i++) {
            let delta=vec2<i32>(2*(i%2)-1,2*(i/2)-1);
            let px=clamp(vec2<i32>(pos)+delta,vec2<i32>(0),vec2<i32>(frame.viewport.xy)-vec2<i32>(1));
            let tap=textureLoad(ao_map,px,0).rg;
            let code=u32(round(255.0*tap.y));
            sum+=vec3<f32>(tap.x,f32(code&15u)/15.0,f32(code>>4u)/15.0);
        }
        return sum*0.25;
    }
    // The AO map is a view target: target_uv keeps the taps inside the
    // part the view drew.
    // Reference views sample texel centres. In game views shift half a
    // pixel to cover all 16 rotation phases in four bilinear taps.
    let origin = pos - vec2<f32>(select(0.0, 0.5, game_filters()));
    var s = vec2<f32>(0.0);
    s = s + textureSampleLevel(ao_map, clamp_sampler, target_uv(origin + vec2<f32>(-1.0, -1.0)), 0.0).rg;
    s = s + textureSampleLevel(ao_map, clamp_sampler, target_uv(origin + vec2<f32>(1.0, -1.0)), 0.0).rg;
    s = s + textureSampleLevel(ao_map, clamp_sampler, target_uv(origin + vec2<f32>(-1.0, 1.0)), 0.0).rg;
    s = s + textureSampleLevel(ao_map, clamp_sampler, target_uv(origin + vec2<f32>(1.0, 1.0)), 0.0).rg;
    s*=0.25;
    return select(vec3<f32>(s,1.0),vec3<f32>(s.x,1.0,s.y),moon);
}
