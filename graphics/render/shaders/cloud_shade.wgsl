// The shadow of painted clouds on a plane at their base: the share of the
// sun's light (b) and the moon's (a) that comes through (god3.cloud_shade).
// The table of the BRDF is in the other two, for the lit pass to read both
// from one picture (lit_pass.wgsl).
// The plane is finest around the camera and reaches to the horizon.
#include "cloud_cover.wgsl"
#include "fullscreen.wgsl"

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

fn shade(at: vec2<f32>, dir: vec3<f32>, width: f32) -> f32 {
    if (dir.y <= 0.0) { return 1.0; }
    let slope = dir / max(dir.y, 0.06);
    let lod = clamp(log2(width * deck_layer.w * 128.0), 0.0, 5.0);
    var depth = 0.0;
    var last = 0.0;
    for (var i = 1; i <= 14; i++) {
        // Most clouds are low in the layer.
        let f = f32(i) / 14.0;
        let next = f * f * deck_layer.y;
        let h = 0.5 * (last + next);
        let p = vec3<f32>(at.x + slope.x * h, deck_layer.x + h, at.y + slope.z * h);
        let w = cloud_weather(p.xz);
        depth += cloud_density(p, w, 0.0, lod) * (next - last) * (1.0 + 0.8 * w.rain);
        last = next;
    }
    // Some light comes through any cloud, scattered on the way.
    let tau = depth * deck_layer.z * length(slope);
    return max(exp(-tau), 0.6 / (1.0 + 0.12 * tau) * smoothstep(0.0, 8.0, tau) * 0.1);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
    let c = pos.xy / 512.0 * 2.0 - 1.0;
    let away = 1.0 - abs(c);
    let at = clouds.shade.xy + clouds.sky.w * c / away;
    let width = clouds.sky.w / 256.0 / min(away.x * away.x, away.y * away.y);
    // A half float stores the ten-bit pair exactly. Single decks keep
    // the original unquantized transmission. RG is reserved for the BRDF.
    let pair=clouds.upper_layer.y>0.0;
    var transmission=vec2<f32>(0.0);
    for(var k=0u;k<select(1u,2u,pair);k++){
        select_deck(k==1u);
        var light=vec2<f32>(1.0);
        for(var j=0u;j<2u;j++){
            if j>0u && !any(clouds.moon_light.rgb>vec3<f32>(0.0)){break;}
            let sun=shade(at,select(clouds.sun_dir.xyz,clouds.moon_dir.xyz,j==1u),width);
            if j==0u{light.x=sun;}else{light.y=sun;}
        }
        if pair{transmission+=round(clamp(light,vec2<f32>(0.0),vec2<f32>(1.0))*31.0)*select(1.0,32.0,k>0u);}
        else{transmission=light;}
    }
    let brdf = textureSampleLevel(cloud_last, cloud_clamp, pos.xy / 512.0, 0.0).rg;
    return vec4<f32>(brdf,transmission);
}
