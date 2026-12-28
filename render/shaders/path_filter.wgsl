// Traced lighting, second stage: accumulate each pixel over frames
// (cs_accumulate), then smooth it over ever wider neighbourhoods that stay
// on its surface (cs_smooth1 to cs_smooth16), after Schied et al. 2017,
// Spatiotemporal Variance-Guided Filtering.
#include "frame.wgsl"
#include "path_compute.wgsl"
#include "path_data.wgsl"
#include "path_gloss.wgsl"
#include "path_motion.wgsl"

fn path_word(i: u32) -> u32 { return path_data[i]; }

fn path_moved(px: vec2<i32>) -> vec4<f32> {
    if (textureDimensions(path_velocity).x <= 1u) { return vec4<f32>(0.0); }
    return textureLoad(path_velocity, path_global(px), 0);
}

fn path_store(i: u32, l: PathLight) {
    let w = path_encode(l);
    path_data[i] = w.x;
    path_data[i + 1u] = w.y;
    path_data[i + 2u] = w.z;
    path_data[i + 3u] = w.w;
}

// Rounds to a half float up or down by chance. A long history changes by
// less than the precision of its storage and would otherwise stop at a wrong
// value, or drift where a driver cuts the last bits off.
fn path_dither(v: vec3<f32>, r: f32) -> vec3<f32> {
    let e = max(bitcast<vec3<u32>>(abs(v)) >> vec3<u32>(23u), vec3<u32>(113u));
    let step = bitcast<vec3<f32>>((e - vec3<u32>(10u)) << vec3<u32>(23u));
    return floor(v / step + r) * step;
}

// Weight of a new frame in the short memory.
const PATH_RECENT: f32 = 0.2;

struct PathPast {
    light: PathLight,
    frames: f32,
    recent: vec2<f32>, // brightness over the last few frames
};

// This frame's brightness around a pixel, on its own surface.
struct PathNear {
    sum: vec2<f32>,
    square: vec2<f32>,
    count: f32,
};

// Adds pixel c, if it shows the surface here. Returns its brightness, then
// whether it does.
fn path_look(near: ptr<function, PathNear>, c: vec2<i32>, here: PathSurface) -> vec3<f32> {
    let none = vec3<f32>(0.0);
    if (any(c < vec2<i32>(0)) || any(c >= path_size())) { return none; }
    let s = path_surface(path_at(path_surfaces(false), 3u, c));
    if (s.z <= 0.0 || s.kind != here.kind || abs(s.z - here.z) > 0.05 * path_scale(here.z, false) || dot(s.n, here.n) < 0.8) { return none; }
    let l = path_light(path_at(PATH_A, 4u, c));
    let v = vec2<f32>(path_luma(l.diffuse), path_luma(l.specular));
    (*near).sum += v;
    (*near).square += v * v;
    (*near).count += 1.0;
    return vec3<f32>(v, 1.0);
}

// What the smoothing receives for an estimate with second moments in extra:
// the variance left after accumulation, over time once there are enough
// frames, else over the neighbourhood. A few samples say little about the
// pixel or its variance: then let the smoothing reach further, and pull
// lone bright pixels to the range around them. This is only for display,
// the history keeps their light.
fn path_shown(kept: PathLight, frames: vec2<f32>, near: PathNear) -> PathLight {
    var out = kept;
    let mean = near.sum / max(near.count, 1.0);
    let spread = max(near.square / max(near.count, 1.0) - mean * mean, vec2<f32>(0.0));
    let few = vec2<f32>(1.0) / frames;
    let level = vec2<f32>(path_luma(kept.diffuse), path_luma(kept.specular));
    let over_time = max(kept.extra - level * level, vec2<f32>(0.0));
    let lonely = select(spread, max(spread, mean * mean), near.count < 6.0);
    out.extra = mix(lonely, over_time, smoothstep(vec2<f32>(6.0), vec2<f32>(16.0), frames)) * few * (1.0 + 8.0 * few * few);
    let ceiling = mean + sqrt(spread) * (2.0 + 0.5 * frames);
    if (near.count >= 6.0 && path_word(13u) != PATH_B) {
        if (level.x > ceiling.x) { out.diffuse *= ceiling.x / level.x; }
        if (level.y > ceiling.y) { out.specular *= ceiling.y / level.y; }
    }
    return out;
}

// The last frame's estimate around a place in it, from the pixels there
// that saw the same surface.
fn path_past(at: vec2<f32>, there: vec3<f32>, here: PathSurface) -> PathPast {
    var past = PathPast(PathLight(vec3<f32>(0.0), vec3<f32>(0.0), vec2<f32>(0.0)), 0.0, vec2<f32>(0.0));
    let grid = at - 0.5;
    let base = vec2<i32>(floor(grid));
    let f = fract(grid);
    var weight = 0.0;
    var frames = 0.0;
    for (var k = 0; k < 4; k++) {
        let bit = vec2<i32>(k & 1, k >> 1u);
        let c = base + bit;
        if (any(c < vec2<i32>(0)) || any(c >= path_old_size())) { continue; }
        let s = path_surface(path_at(path_surfaces(true), 3u, c));
        if (s.z <= 0.0 || !path_same(here, s, there, path_position(c, s.z, true))) { continue; }
        let side = select(vec2<f32>(1.0) - f, f, bit == vec2<i32>(1));
        let w = side.x * side.y;
        let i = path_at(path_history(true), 6u, c);
        let l = path_light(i);
        past.light.diffuse += l.diffuse * w;
        past.light.specular += l.specular * w;
        past.light.extra += l.extra * w;
        frames += unpack2x16float(path_word(i + 4u)).x * w;
        past.recent += unpack2x16float(path_word(i + 5u)) * w;
        weight += w;
    }
    if (weight < 0.01) { return past; }
    past.light.diffuse /= weight;
    past.light.specular /= weight;
    past.light.extra /= weight;
    past.recent /= weight;
    past.frames = frames / weight;
    return past;
}

// Whether the pane and the receiver that a path met rest since the last
// frame. A path that met nothing, or the sky, has no receiver to move.
fn path_glass_still(key:u32,old:bool)->bool{
    let bit=select(16u,17u,old);
    for(var k=0u;k<2u;k++){
        let slot=(key>>(16u*k))&65535u;
        if k==1u && (slot==0u || slot==65535u) {continue;}
        if slot==0u || slot>path_word(47u) {return false;}
        let word=path_word(PATH_LIGHTS+4u*path_word(11u)+13u*(slot-1u)+12u);
        if ((word>>bit)&1u)==0u {return false;}
    }
    return true;
}

// The same for all of one lobe's paths around a pixel: one path a frame
// does not tell everything that shows there.
fn path_glass_rests(at:vec2<i32>,j:u32,old:bool)->bool{
    let size=select(path_size(),path_old_size(),old);
    for(var k=0;k<25;k++){
        let q=at+vec2<i32>(k%5,k/5)-2;
        if any(q<vec2<i32>(0)) || any(q>=size) {continue;}
        if path_word(path_at(path_surfaces(old),3u,q)+2u)>>24u!=PATH_GLASS {continue;}
        if !path_glass_still(path_word(path_at(path_reservoirs(old),2u,q)+j),old) {return false;}
    }
    return true;
}

// Glass has no diffuse surface or lamp reservoir. The two RGB fields
// hold transmitted and reflected light. The two reservoir words identify
// each path's pane and receiver. Reproject and reject each independently.
fn path_glass_history(px:vec2<i32>,here:PathSurface,raw:PathLight,at:u32,dest:u32){
    let expected=unpack2x16float(path_word(at+3u));
    let size=path_old_size();
    var age=vec2<f32>(1.0);
    var kept=raw;
    let l=vec2<f32>(path_luma(raw.diffuse),path_luma(raw.specular));
    kept.extra=l*l;
    // Where neither the eye nor what the paths meet moves, a pixel keeps
    // its history. Rough glass and the far face of a slab send each frame's
    // path elsewhere, which says nothing about the picture.
    var home=vec2<i32>(-1);
    if path_has_history() && !path_flag(PATH_MOVED) {
        let world=path_position(px,here.z,false);
        let there=path_reproject(world);
        let q=vec2<i32>(floor(there.xy));
        if there.z>0.0 && all(q<size) {
            let old=path_surface(path_at(path_surfaces(true),3u,q));
            if old.z>0.0 && path_same(here,old,world,path_position(q,old.z,true)) {home=q;}
        }
    }
    for(var j=0u;j<2u;j++){
        var q=home;
        if q.x>=0 && path_glass_still(path_word(path_at(path_reservoirs(false),2u,px)+j),false) &&
            path_glass_still(path_word(path_at(path_reservoirs(true),2u,q)+j),true) {
            // Other paths may have shown here what moved now.
            if !path_glass_rests(px,j,false) || !path_glass_rests(q,j,true) {continue;}
        } else {
            // Something moves: follow this path's image.
            let key=path_word(at+4u+j);
            if key==0u || expected[j]<=0.0 {continue;}
            let coord=unpack2x16unorm(path_word(at+1u+j))*vec2<f32>(size);
            q=vec2<i32>(floor(coord));
            if any(q>=size) {continue;}
            let old=path_surface(path_at(path_surfaces(true),3u,q));
            if old.kind!=PATH_GLASS || dot(old.n,here.n)<0.94 {continue;}
            if path_word(path_at(path_reservoirs(true),2u,q)+j)!=key {continue;}
            let distance=unpack2x16float(path_word(path_at(path_history(true),6u,q)+5u))[j];
            if abs(distance-expected[j])>0.01+0.025*expected[j] {continue;}
        }
        let i=path_at(path_history(true),6u,q);
        let h=path_light(i);
        let frames=unpack2x16float(path_word(i+4u))[j];
        let count=min(path_float(12u),min(path_float(14u),frames)+1.0);
        age[j]=count;
        if j==0u {kept.diffuse=mix(h.diffuse,raw.diffuse,1.0/count);}
        else {kept.specular=mix(h.specular,raw.specular,1.0/count);}
        kept.extra[j]=mix(h.extra[j],kept.extra[j],1.0/count);
    }
    let random=path_random(vec2<u32>(path_global(px)),1u);
    kept.diffuse=path_dither(kept.diffuse,random.x);
    kept.specular=path_dither(kept.specular,random.y);
    path_store(at,kept);
    path_data[at+4u]=pack2x16float(age);
    path_data[at+5u]=pack2x16float(raw.extra);
    var near=PathNear(vec2<f32>(0.0),vec2<f32>(0.0),0.0);
    if any(age<vec2<f32>(16.0)) {
        for(var y=-2;y<=2;y++){
            for(var x=-2;x<=2;x++){path_look(&near,px+vec2<i32>(x,y),here);}
        }
    }
    path_store(dest,path_shown(kept,age,near));
}

@compute @workgroup_size(8, 8)
fn cs_accumulate(@builtin(global_invocation_id) id: vec3<u32>) {
    let size = path_size();
    let px = vec2<i32>(id.xy);
    if (any(px >= size)) { return; }
    let here = path_surface(path_at(path_surfaces(false), 3u, px));
    let kept_at = path_at(path_history(false), 6u, px);
    let out_at = path_at(PATH_B, 4u, px);
    if (here.z <= 0.0) {
        for (var i = 0u; i < 6u; i++) { path_data[kept_at + i] = 0u; }
        for (var i = 0u; i < 4u; i++) { path_data[out_at + i] = 0u; }
        return;
    }
    let raw = path_light(path_at(PATH_A, 4u, px));
    if here.kind==PATH_LAMP {
        for(var j=0u;j<6u;j++){path_data[kept_at+j]=0u;}
        path_store(out_at,raw);
        return;
    }
    if here.kind==PATH_GLASS && path_flag(PATH_SPLIT_GLASS) {
        path_glass_history(px,here,raw,kept_at,out_at);
        return;
    }
    if path_flag(PATH_REVEAL) && raw.extra.y<0.0 {
        // Reusing a settled estimate does not add an independent sample.
        // Preserve both moments and the age without rounding them again.
        let i=path_word(kept_at);
        for(var j=0u;j<6u;j++){path_data[kept_at+j]=path_word(i+j);}
        var held=path_light(i);
        let mean=vec2<f32>(path_luma(held.diffuse),path_luma(held.specular));
        let age=unpack2x16float(path_word(i+4u)).x;
        held.extra=max(held.extra-mean*mean,vec2<f32>(0.0))/max(1.0,age);
        path_store(out_at,held);
        return;
    }
    let world = path_position(px, here.z, false);
    let limit = path_float(12u);
    let moved = path_flag(PATH_MOVED);

    var past = PathPast(PathLight(vec3<f32>(0.0), vec3<f32>(0.0), vec2<f32>(0.0)), 0.0, vec2<f32>(0.0));
    var home = vec2<i32>(-1);
    var gloss_frames = 0.0;
    if (path_has_history()) {
        let was = path_follow(px, world, here);
        let old = was.at;
        // Whether the surface itself moved, and not only the camera.
        let carried = distance(was.world, world) > 0.004 * path_scale(here.z, false) + 0.002;
        if (old.z > 0.0) {
            past = path_past(old.xy, was.world, here);
            home = vec2<i32>(floor(old.xy));
            gloss_frames = past.frames;
        }
        if ((moved || carried) && here.rough < 0.5 && here.kind == PATH_OPAQUE) {
            // What a mirror shows moves like its image behind the surface,
            // not like the surface. Where a moving mirror showed it is
            // unknown.
            let eye = path_origin(px, false);
            let image = path_reproject(world + normalize(world - eye) * raw.extra.x);
            var mirrored = PathPast(PathLight(vec3<f32>(0.0), vec3<f32>(0.0), vec2<f32>(0.0)), 0.0, vec2<f32>(0.0));
            if (!carried && raw.extra.x > 0.0 && image.z > 0.0) { mirrored = path_past(image.xy, world, here); }
            let blend = smoothstep(0.5, 0.15, here.rough);
            if (mirrored.frames > 0.0) {
                past.light.specular = mix(past.light.specular, mirrored.light.specular, blend);
                past.light.extra.y = mix(past.light.extra.y, mirrored.light.extra.y, blend);
                gloss_frames = mix(gloss_frames, mirrored.frames, blend);
            } else {
                gloss_frames = min(gloss_frames, mix(limit, 6.0, blend));
            }
        }
        // Behind glass things move by their own parallax.
        if (moved && here.kind == PATH_GLASS) { gloss_frames = min(gloss_frames, 6.0); }
    }

    // Compare the last few frames nearby with the long past there. A
    // difference that noise cannot explain means the light changed: forget
    // faster. One frame alone is too noisy to tell.
    var near = PathNear(vec2<f32>(0.0), vec2<f32>(0.0), 0.0);
    var then = vec2<f32>(0.0);
    var same_now = vec2<f32>(0.0);
    var noise = vec2<f32>(0.0);
    var compared = 0.0;
    for (var y = -2; y <= 2; y++) {
        for (var x = -2; x <= 2; x++) {
            let off = vec2<i32>(x, y);
            let v = path_look(&near, px + off, here);
            if (v.z == 0.0) { continue; }
            let o = home + off;
            if (home.x < 0 || past.frames <= 0.0 || any(o < vec2<i32>(0)) || any(o >= path_old_size())) { continue; }
            let i = path_at(path_history(true), 6u, o);
            if (unpack2x16float(path_word(i + 4u)).x <= 0.0) { continue; }
            let h = path_light(i);
            let b = vec2<f32>(path_luma(h.diffuse), path_luma(h.specular));
            then += b;
            noise += max(h.extra - b * b, vec2<f32>(0.0));
            same_now += mix(unpack2x16float(path_word(i + 5u)), v.xy, PATH_RECENT);
            compared += 1.0;
        }
    }
    let mean = near.sum / max(near.count, 1.0);
    let spread = max(near.square / max(near.count, 1.0) - mean * mean, vec2<f32>(0.0));
    // The renderer knows when lamps are switched or replaced.
    var frames = min(vec2<f32>(past.frames, gloss_frames), vec2<f32>(path_float(14u)));
    if (compared >= 9.0) {
        let a = same_now / compared;
        let b = then / compared;
        // The past knows of rare bright samples that these few lack.
        // Reservoirs pass one choice on to neighbours and later frames, so
        // that fewer of these samples are independent.
        let alone = compared * select(1.0, 0.125, path_flag(PATH_REUSE));
        let bound = 4.0 * sqrt(max(spread, noise / compared) * PATH_RECENT / alone) + 0.05 * (abs(a) + abs(b)) + 0.00001;
        let gap = abs(a - b);
        let trust = min(vec2<f32>(1.0), bound / max(gap, vec2<f32>(0.000001)));
        frames *= trust * trust;
    }
    frames = min(frames, vec2<f32>(limit - 1.0)) + 1.0;

    let v = vec2<f32>(path_luma(raw.diffuse), path_luma(raw.specular));
    let r = path_random(vec2<u32>(path_global(px)), 1u);
    var kept = PathLight(mix(past.light.diffuse, raw.diffuse, 1.0 / frames.x), mix(past.light.specular, raw.specular, 1.0 / frames.y), vec2<f32>(0.0));
    kept.extra = mix(past.light.extra, v * v, vec2<f32>(1.0) / frames);
    kept.diffuse = path_dither(kept.diffuse, r.x);
    kept.specular = path_dither(kept.specular, r.y);
    path_store(kept_at, kept);
    path_data[kept_at + 4u] = pack2x16float(vec2<f32>(min(frames.x, frames.y), raw.extra.x));

    let few = vec2<f32>(1.0) / frames;
    path_data[kept_at + 5u] = pack2x16float(min(mix(past.recent, v, max(few, vec2<f32>(PATH_RECENT))), vec2<f32>(60000.0)));
    path_store(out_at, path_shown(kept, frames, near));
}

fn path_smooth(px: vec2<i32>, reach: i32, source: u32, dest: u32) {
    let size = path_size();
    if (any(px >= size)) { return; }
    let here = path_surface(path_at(path_surfaces(false), 3u, px));
    var sum = path_light(path_at(source, 4u, px));
    if (here.z > 0.0 && here.kind!=PATH_LAMP) {
        let p = path_position(px, here.z, false);
        let level = vec2<f32>(path_luma(sum.diffuse), path_luma(sum.specular));
        let solid = here.kind == PATH_OPAQUE;
        // Glass shows edges that its own surface says nothing about.
        // Reservoirs carry a choice through some frames, so that the noise
        // falls later than the variance of independent samples would.
        var alike = 1.0;
        if (path_flag(PATH_REUSE)) { alike = clamp(unpack2x16float(path_word(path_at(path_history(false), 6u, px) + 4u)).x, 1.0, 6.0); }
        let tolerance = select(1.2, 3.0, solid) * sqrt(max(sum.extra, vec2<f32>(0.0)) * alike) + 0.002 * abs(level) + 0.00001;
        // A polished surface shows a sharp picture: smooth it less widely.
        let glossy = f32(reach) <= 1.0 + 40.0 * here.rough;
        let facing_power = mix(256.0, 32.0, min(1.0, 2.0 * here.rough));
        var weight = vec2<f32>(1.0);
        for (var y = -1; y <= 1; y++) {
            for (var x = -1; x <= 1; x++) {
                if (x == 0 && y == 0) { continue; }
                let c = px + vec2<i32>(x, y) * reach;
                if (any(c < vec2<i32>(0)) || any(c >= size)) { continue; }
                let s = path_surface(path_at(path_surfaces(false), 3u, c));
                if (s.z <= 0.0 || s.kind != here.kind) { continue; }
                let flat_part = max(0.0, 1.0 - abs(dot(here.n, path_position(c, s.z, false) - p)) / (0.01 * path_scale(here.z, false) + 0.002));
                if (flat_part <= 0.0) { continue; }
                let facing = max(dot(s.n, here.n), 0.0);
                let l = path_light(path_at(source, 4u, c));
                let gap = abs(vec2<f32>(path_luma(l.diffuse), path_luma(l.specular)) - level) / tolerance;
                var w = vec2<f32>(select(0.5, 0.25, x != 0 && y != 0) * flat_part) * exp(-gap);
                w.x *= pow(facing, 32.0);
                w.y *= pow(facing, facing_power) * max(0.0, 1.0 - 8.0 * abs(s.rough - here.rough));
                if (!solid && (!path_flag(PATH_SPLIT_GLASS) || reach>2)) { w.x = 0.0; }
                if (!glossy && solid) { w.y = 0.0; }
                if (!solid && reach > 2) { w.y = 0.0; }
                sum.diffuse += l.diffuse * w.x;
                sum.specular += l.specular * w.y;
                sum.extra += l.extra * w * w;
                weight += w;
            }
        }
        sum.diffuse /= weight.x;
        sum.specular /= weight.y;
        sum.extra /= weight * weight;
    }
    path_store(path_at(dest, 4u, px), sum);
}

@compute @workgroup_size(8, 8)
fn cs_smooth1(@builtin(global_invocation_id) id: vec3<u32>) { path_smooth(vec2<i32>(id.xy), 1, PATH_B, PATH_A); }

@compute @workgroup_size(8, 8)
fn cs_smooth2(@builtin(global_invocation_id) id: vec3<u32>) { path_smooth(vec2<i32>(id.xy), 2, PATH_A, PATH_B); }

@compute @workgroup_size(8, 8)
fn cs_smooth4(@builtin(global_invocation_id) id: vec3<u32>) { path_smooth(vec2<i32>(id.xy), 4, PATH_B, PATH_A); }

@compute @workgroup_size(8, 8)
fn cs_smooth8(@builtin(global_invocation_id) id: vec3<u32>) { path_smooth(vec2<i32>(id.xy), 8, PATH_A, PATH_B); }

@compute @workgroup_size(8, 8)
fn cs_smooth16(@builtin(global_invocation_id) id: vec3<u32>) { path_smooth(vec2<i32>(id.xy), 16, PATH_B, PATH_A); }
