// Draws all volumes that overlap in one march, so that each hides and lights
// the others in the right order. A draw covers a slab of depth: the
// transparent surfaces inside a volume are drawn between slabs.
#include "frame.wgsl"
#include "lit_pass.wgsl"
#include "plume_pass.wgsl"
#include "plume_sample.wgsl"
#include "fog.wgsl"
#include "air_media.wgsl"
#include "view_ray.wgsl"

struct PlumeOut {
    @builtin(position) clip: vec4<f32>,
    @location(0) @interpolate(flat) slab: vec4<u32>, // nearest and farthest depth, which volumes, frame
};

@vertex
fn vs_main(@builtin(vertex_index) i: u32, @location(0) slab: vec4<u32>, @location(1) rect: vec4<f32>) -> PlumeOut {
    var corner = array<vec2<f32>, 6>(vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 0.0), vec2<f32>(1.0, 1.0),
        vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 1.0), vec2<f32>(0.0, 1.0));
    var out: PlumeOut;
    out.clip = vec4<f32>(mix(rect.xy, rect.zw, corner[i]), 0.0, 1.0);
    out.slab = slab;
    return out;
}

#include "plume_lit.wgsl"
#ifdef EFFECT_GUIDE
#include "plume_motion.wgsl"
#endif

// The scene's shadow on a point in the air, from one filtered comparison.
fn plume_sunlit(p: vec3<f32>, away: f32) -> f32 {
    var c = 0u;
    while (c < frame.counts.y && away > frame.cascade_splits[c]) { c++; }
    if (frame.sun_dir.w <= 0.0 || c >= frame.counts.y) { return 1.0; }
    let clip = frame.cascades[c] * vec4<f32>(p, 1.0);
    let uv = vec2<f32>(0.5 + 0.5 * clip.x, 0.5 - 0.5 * clip.y);
    if (any(uv < vec2<f32>(0.0)) || any(uv > vec2<f32>(1.0)) || clip.z < 0.0 || clip.z > 1.0) { return 1.0; }
    return textureSampleCompareLevel(shadow_map, shadow_sampler, uv, i32(c), clip.z + frame.shadow.y);
}

@fragment
fn fs_main(in: PlumeOut) -> @location(0) vec4<f32> {
    let px = vec2<i32>(in.clip.xy);
    let depth = textureLoad(plume_scene, px, 0);
    let uv = in.clip.xy * frame.viewport.zw;
    let far = frame.inv_view_proj * vec4<f32>(uv.x * 2.0 - 1.0, 1.0 - uv.y * 2.0, select(0.5, depth, depth > 0.0), 1.0);
    let point = far.xyz / far.w;
    let ray = view_ray(point);
    let dir = ray.dir;
    let ahead = -(frame.view * vec4<f32>(dir, 0.0)).z; // depth along the view for each metre of the ray
    let origin = ray.origin;
    let stop = min(min(select(1e6, distance(point, origin), depth > 0.0), ray.kept.y), bitcast<f32>(in.slab.y) / ahead);
    let begin = max(ray.kept.x, bitcast<f32>(in.slab.x) / ahead);

    // Intervals of the volumes that this ray meets.
    var ids: array<u32, 8>;
    var spans: array<vec2<f32>, 8>;
    var count = 0u;
    var t = 1e6;
    var end = 0.0;
    for (var i = 0u; i < plumes.count.x && count < 8u; i++) {
        if ((in.slab.z & (1u << i)) == 0u) { continue; }
        let s = plume_span(i, origin, dir);
        let span = vec2<f32>(max(s.x, begin), min(s.y, stop));
        if (span.y <= span.x) { continue; }
        ids[count] = i;
        spans[count] = span;
        count++;
        t = min(t, span.x);
        end = max(end, span.y);
    }
    if (count == 0u) { discard; }

    let toward = -frame.sun_dir.xyz;
    let facing = dot(dir, toward);
    let ambient = textureSampleLevel(env_irradiance, clamp_sampler, vec3<f32>(0.0, 1.0, 0.0), 0, 0.0).rgb * frame.env.x;
    let floor_light = textureSampleLevel(env_irradiance, clamp_sampler, vec3<f32>(0.0, -1.0, 0.0), 0, 0.0).rgb * frame.env.x;
    // Neighbouring pixels start at different depths. The slab keeps the
    // pattern, so that two slabs meet without a seam.
    let noise = fract(52.9829189 * fract(dot(in.clip.xy, vec2<f32>(0.06711056, 0.00583715))) + f32(in.slab.w) * 0.618034);
    let least = (end - t) / 160.0;
    var first = true;
    var thru = 1.0;
    var color = vec3<f32>(0.0);
    var reach = 0.0; // distance, weighted by what is seen there
    var flame = 0.0; // what is seen without hiding anything
#ifdef EFFECT_GUIDE
    var prior=vec4<f32>(0.0);
#endif
    for (var n = 0; n < 200 && t < end && thru > 0.004; n++) {
        // The step is a cell of the finest volume here, and grows behind smoke.
        var stride = 1e6;
        var next = 1e6;
        for (var k = 0u; k < count; k++) {
            if (t >= spans[k].y) { continue; }
            if (t < spans[k].x) { next = min(next, spans[k].x - t); continue; }
            stride = min(stride, max(least, plumes.items[ids[k]].range.w * (1.6 - 0.6 * thru)));
        }
        if (stride > 1e5) {
            t += next + 1e-4;
            continue;
        }
        stride = min(min(stride, next + 1e-4), end - t);
        let at = t + stride * noise;
        let p = origin + dir * at;
        var extinction = 0.0;
        var light = vec3<f32>(0.0);
        var given = vec3<f32>(0.0);
        var skip = 1e6;
        for (var k = 0u; k < count; k++) {
            if (at < spans[k].x || at > spans[k].y) { continue; }
            let i = ids[k];
            let c = plume_cells(i, p);
            let v = plume_at(i, c);
            if (v.empty) {
                // To the far side of the brick.
                let d = plume_turned(i, dir);
                let q = plume_cells(i, origin + dir * t);
                let wall = select(v.brick, v.brick + 8.0, d > vec3<f32>(0.0));
                let way = (wall - q) / select(d, vec3<f32>(1e-7), abs(d) < vec3<f32>(1e-7));
                skip = min(skip, max(stride, min(way.x, min(way.y, way.z))));
                continue;
            }
            skip = 0.0;
            let e = plume_extinction(i, v.value);
            extinction += e;
            let glow=plume_glow(i,v.value);
            light += glow;
            given += glow;
#ifdef EFFECT_GUIDE
            // Pure emission can be visible even at zero extinction.
            let importance=thru*stride*(e+dot(glow,scene_luma()));
            var old=p;
            let size=plumes.items[i].bricks.w;
            if importance>0.0 && size>1u && plumes.items[i].motion.x!=0u {
                let delta=plume_motion(i,clamp(c,vec3<f32>(0.0),vec3<f32>(f32(size-1u))));
                old=plume_place(i,c-delta);
            }
            prior+=vec4<f32>(old,1.0)*importance;
#endif
            let scatter = plumes.items[i].range.x * v.value.x;
            if (scatter * stride < 1e-4) { continue; }
            let lit = plume_lit(i, c);
            var sun = vec3<f32>(0.0);
            if (lit.sun > 0.002 && plumes.sun.w > 0.0) {
                // The second and third terms stand for light that scattered
                // more than once: less directed and deeper (Wrenninge et al.
                // 2013, Oz: The Great and Volumetric).
                let g = plumes.items[i].albedo.w;
                let phase = plume_phase(g, facing) * lit.sun + 0.5 * plume_phase(g * 0.5, facing) * sqrt(lit.sun) + 0.25 * sqrt(sqrt(lit.sun));
                sun = frame.sun_color.rgb * (0.25 * phase * plume_sunlit(p, at * ahead));
            }
            let sky = mix(floor_light, ambient, 0.75) * (0.12 + 0.88 * lit.sky);
            light += scatter * plumes.items[i].albedo.rgb * (sun + sky + lit.glow);
        }
        if (skip > 0.0 && skip < 1e5) {
            t += min(skip, next) + 1e-4;
            continue;
        }
        let through = exp(-extinction * stride);
        // What thin flames give off counts in full, though they hide nothing.
        let seen = thru * select(stride, (1.0 - through) / max(extinction, 1e-6), extinction * stride > 1e-3);
        color += seen * light;
        let bright = seen * dot(given, scene_luma());
        reach += (thru * (1.0 - through) + bright) * at;
        flame += bright;
        thru *= through;
        t += stride;
    }
    let cover = 1.0 - thru;
    if (cover <= 0.0 && all(color <= vec3<f32>(0.0))) { discard; }
    // The air in front of it, as far as its middle.
    let away = reach / max(cover + flame, 1e-4);
    color = in_air(color, cover, origin + dir * away);
    if (frame.fog.x > 0.0) {
        color = mix(color, fog_light(dir) * cover, fog_cover(dir, away));
    }
    color = in_volumes(color, cover, origin + dir * away);
#ifdef EFFECT_GUIDE
    let energy=max(dot(color,scene_luma()),0.0);
    let weight=max(cover,energy/(1.0+energy));
    let clip=frame.motion_previous*prior;
    let now=in.clip.xy*frame.viewport.zw*vec2<f32>(2.0,-2.0)+vec2<f32>(-1.0,1.0)-frame.temporal_jitter.xy;
    if clip.w<=0.0 {return vec4<f32>(0.0,0.0,-weight,weight);}
    return vec4<f32>((clip.xy/clip.w-now)*weight,log2(1.0+energy)*weight,weight);
#else
    return vec4<f32>(color, cover);
#endif
}
