// Screen-space ambient occlusion (god3.ssao, §6 indoor lighting): a
// normal-oriented hemisphere of 8 or 12 samples around each pixel's view-space
// position, rotated per pixel by a 4x4 pattern the opaque pass blurs away.
// The green channel holds directional contact shadows: a short ray march
// through the depth buffer towards the sun, which catches the small
// contacts a shadow map is too coarse for (feet on the floor, a cup on a
// table).
#include "frame.wgsl"
#include "ao_pass.wgsl"
#include "fullscreen.wgsl"

// The same two-depth layout as the decal pass. An unrestricted light
// aliases the depth prepass and requires no extra draw.
@group(2) @binding(0) var sun_blockers: texture_depth_2d;
@group(2) @binding(1) var moon_blockers: texture_depth_2d;
var<private> lunar_contact: bool;



@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    return fullscreen(i, 0.0);
}

// A camera's projection, and its inverse, scale x and y and mix in nothing
// but depth, so a few of the 16 products are enough.
fn depth_at(px: vec2<i32>) -> f32 {
    let q = clamp(px, vec2<i32>(0), vec2<i32>(frame.viewport.xy) - vec2<i32>(1));
    return max(textureLoad(scene_depth, q, 0), 1e-7);
}

fn view_pos(px: vec2<i32>) -> vec3<f32> {
    let q = clamp(px, vec2<i32>(0), vec2<i32>(frame.viewport.xy) - vec2<i32>(1));
    return reconstruct(q, textureLoad(scene_depth, q, 0));
}

fn reconstruct(q: vec2<i32>, depth: f32) -> vec3<f32> {
    let d = max(depth, 1e-7);
    let uv = (vec2<f32>(q) + 0.5) * frame.viewport.zw;
#ifdef OBLIQUE
    // A clip plane tilts the near plane, so depth mixes in x and y too.
    let p = frame.inv_proj * vec4<f32>(uv.x * 2.0 - 1.0, 1.0 - uv.y * 2.0, d, 1.0);
    return p.xyz / max(p.w, 1e-6); // depth 0 lies past infinity
#endif
    let at = frame.inv_proj[2] * d + frame.inv_proj[3];
    let xy = vec2<f32>(frame.inv_proj[0].x * (uv.x * 2.0 - 1.0), frame.inv_proj[1].y * (1.0 - uv.y * 2.0));
    return vec3<f32>(xy + at.xy, at.z) / at.w;
}

// The view-space z of what the image shows at px: view_pos(px).z.
fn view_z(px: vec2<i32>) -> f32 {
#ifdef OBLIQUE
    return view_pos(px).z;
#endif
    let at = frame.inv_proj[2].zw * depth_at(px) + frame.inv_proj[3].zw;
    return at.x / at.y;
}

// Where a view-space point lies in the image (0 to 1), and its w.
fn image_uv(s: vec3<f32>) -> vec3<f32> {
    let at = frame.proj[2].xyw * s.z + frame.proj[3].xyw;
    let xy = vec2<f32>(frame.proj[0].x * s.x, frame.proj[1].y * s.y) + at.xy;
    return vec3<f32>(xy / at.z * vec2<f32>(0.5, -0.5) + 0.5, at.z);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
    let px = vec2<i32>(pos.xy);
    let depth = textureLoad(scene_depth, px, 0);
    if (depth <= 0.0) {
        return vec4<f32>(1.0);
    }
    let p = reconstruct(px, depth);
    var ao = vec3<f32>(1.0,0.5,0.5);
    if (frame.soft.z > 0.5) {
        ao = occlusion(px, p);
    }
    var contact = 1.0;
    if (frame.soft.y > 0.0) {
        if frame.sun_dir.w>0.0 {
            contact = contact_shadow(px,p,frame.sun_dir.xyz,frame.soft.x);
        }
        if frame.moon_dir.w>0.0 {
            lunar_contact = true;
            let moon = contact_shadow(px,p,frame.moon_dir.xyz,frame.moon_color.w);
            // Keep both bent-normal components. Only a simultaneous
            // pair of shadow casters shares the 8-bit contact channel.
            contact = select(moon,(round(contact*15.0)+16.0*round(moon*15.0))/255.0,frame.sun_dir.w>0.0);
        }
    }
    return vec4<f32>(ao.x, contact, ao.yz);
}

const CONTACT_STEPS: i32 = 12;
const CONTACT_THICKNESS: f32 = 0.15;

// A projected ray sample carries its view-space depth alongside UV and W.
fn contact_sample(p: vec3<f32>, l: vec3<f32>, step: f32, jitter: f32, i: i32) -> vec4<f32> {
    let s = p + l * (step * (f32(i) + jitter + 0.5));
    return vec4<f32>(image_uv(s), s.z);
}

fn contact_outside(q: vec4<f32>) -> bool {
    return q.z <= 0.0 || q.x < 0.0 || q.y < 0.0 || q.x >= 1.0 || q.y >= 1.0;
}

// A blocker lies in front of the ray, within the thickness of the surface.
fn contact_hit(q: vec4<f32>, bias: f32) -> bool {
    let px = vec2<i32>(q.xy * frame.viewport.xy);
    var depth: f32;
    if lunar_contact { depth = textureLoad(moon_blockers, px, 0); }
    else { depth = textureLoad(sun_blockers, px, 0); }
    let gap = reconstruct(px,depth).z - q.w;
    return gap > bias && gap < CONTACT_THICKNESS;
}

fn contact_ray(px: vec2<i32>, p: vec3<f32>, l:vec3<f32>) -> f32 {
    let step = frame.soft.y / f32(CONTACT_STEPS);
    // Start a little off the surface, jittered per pixel.
    let jitter = f32((px.x & 3) * 4 + (px.y & 3)) / 16.0;
    // Thin bias in proportion to the distance, against self-shadowing.
    let bias = 0.002 * -p.z + 0.01;
    // Once the bias reaches the thickness no sample can pass both tests.
    if (bias >= CONTACT_THICKNESS) { return 1.0; }
    // March four steps per iteration. Keep the tests in ray order so an
    // exit or a nearby blocker avoids the remaining depth reads. Fade out
    // towards the ray's end so the shadow has no hard tip.
    for (var i = 0; i < CONTACT_STEPS; i += 4) {
        let q0 = contact_sample(p, l, step, jitter, i);
        if (contact_outside(q0)) { return 1.0; }
        if (contact_hit(q0, bias)) { return f32(i) / f32(CONTACT_STEPS); }
        let q1 = contact_sample(p, l, step, jitter, i + 1);
        if (contact_outside(q1)) { return 1.0; }
        if (contact_hit(q1, bias)) { return f32(i + 1) / f32(CONTACT_STEPS); }
        let q2 = contact_sample(p, l, step, jitter, i + 2);
        if (contact_outside(q2)) { return 1.0; }
        if (contact_hit(q2, bias)) { return f32(i + 2) / f32(CONTACT_STEPS); }
        let q3 = contact_sample(p, l, step, jitter, i + 3);
        if (contact_outside(q3)) { return 1.0; }
        if (contact_hit(q3, bias)) { return f32(i + 3) / f32(CONTACT_STEPS); }
    }
    return 1.0;
}

// A finite solar disk sweeps a cone. Beyond a subpixel footprint
// integrate a symmetric set of directions on the disk. Nearby contacts
// stay sharp because these rays only separate with blocker distance.
fn contact_shadow(px: vec2<i32>, p: vec3<f32>, direction:vec3<f32>, diameter:f32) -> f32 {
    let light = normalize((frame.view * vec4<f32>(-direction, 0.0)).xyz);
    let radius = min(0.5,0.5*diameter);
    let pixels = radius*frame.soft.y*0.5*frame.viewport.y*frame.proj[1].y/max(-p.z,0.001);
    let center = contact_ray(px,p,light);
    if pixels < 0.35 {return center;}
    let axis = select(vec3<f32>(0.0,0.0,1.0), vec3<f32>(1.0,0.0,0.0), abs(light.z)>0.9);
    let u = normalize(cross(light,axis))*radius*0.7071;
    let v = cross(light,u);
    if game_filters() && frame.temporal_weight>0.0 {
        // Sample a rotating diameter instead of a fixed cross. Preserve
        // the disk's centroid and radial weights on every frame.
        let phase = frame.temporal_jitter.x*min(frame.output_size.x,frame.viewport.x)*0.5;
        let angle = 3.14159265*(phase + 0.25*f32((px.x+2*px.y)&3));
        let spoke = u*cos(angle)+v*sin(angle);
        let pair = contact_ray(px,p,normalize(light+spoke))+contact_ray(px,p,normalize(light-spoke));
        return mix(center,0.2*center+0.4*pair,smoothstep(0.35,1.0,pixels));
    }
    let rim = contact_ray(px,p,normalize(light+u))+contact_ray(px,p,normalize(light-u))+
              contact_ray(px,p,normalize(light+v))+contact_ray(px,p,normalize(light-v));
    return mix(center,0.2*(center+rim),smoothstep(0.35,1.0,pixels));
}

#ifdef HORIZON_AO
// Each tap can be evaluated independently. Issue all five depth reads
// before reducing a half-slice instead of serializing on the horizon.
fn horizon_tap(px:vec2<i32>, offset:vec2<f32>, p:vec3<f32>, v:vec3<f32>, floor_cos:f32) -> f32 {
    let q = px + vec2<i32>(round(offset));
    let delta = view_pos(q) - p;
    let d2 = dot(delta,delta);
    let inv = inverseSqrt(max(d2,1e-10));
    let c = (dot(delta,v)-frame.ao_settings.z)*inv;
    let fade = smoothstep(0.45,1.0,d2*inv/frame.ao_settings.x);
    let outside = any(q<vec2<i32>(0)) || any(q>=vec2<i32>(frame.viewport.xy));
    return select(mix(c,floor_cos,fade),floor_cos,d2<1e-10 || (outside && frame.ao_settings.w<0.5));
}

fn horizon_distance(t:f32, pixels:f32) -> f32 {
    return max(1.0,pixels*t*t);
}

// Integrate the cosine-weighted arc. The projected normal already
// contains length*sin(theta) and length*cos(theta), so the double-angle
// identity removes atan2, sin and cos from both half-slices.
fn horizon_ao(px:vec2<i32>,p:vec3<f32>,n:vec3<f32>)->vec3<f32>{
    let v=normalize(-p);
    let r=frame.ao_settings.x;
    let pixels=clamp(0.5*r*frame.proj[1].y*frame.viewport.y/max(0.001,-p.z),2.0,128.0);
    let phase = select(vec2<f32>(0.0),frame.temporal_jitter.xy*min(frame.output_size.xy,frame.viewport.xy)*0.5,game_filters());
    let spin=fract(dot(vec2<f32>(px),vec2<f32>(0.75487767,0.56984029))+phase.y);
    // Fixed radii miss thin blockers between rings. With stable TAA,
    // stratify distance separately from azimuth, keeping opposite taps
    // paired. Preserve the original radii without temporal accumulation.
    let shift = select(0.0,0.16*fract(phase.x+dot(vec2<f32>(px),vec2<f32>(0.25,0.5))),
                       game_filters() && frame.temporal_weight>0.0);
    let d1 = horizon_distance(0.2-shift,pixels);
    let d2 = horizon_distance(0.4-shift,pixels);
    let d3 = horizon_distance(0.6-shift,pixels);
    let d4 = horizon_distance(0.8-shift,pixels);
    let d5 = horizon_distance(1.0-shift,pixels);
    var visibility=0.0;
    var bent=n;
    for(var k=0;k<3;k++){
        let angle=3.14159265*(f32(k)+spin)/3.0;
        let axis=vec2<f32>(cos(angle),sin(angle));
        let tangent=normalize(cross(cross(v,vec3<f32>(axis,0.0)),v));
        let proj_n=vec2<f32>(dot(n,tangent),max(0.00001,dot(n,v)));
        let sine=clamp(normalize(proj_n).x,-1.0,1.0);
        for(var side=0;side<2;side++){
            let sign_side=2.0*f32(side)-1.0;
            let edge=-sign_side*sine;
            let dir=axis*vec2<f32>(1,-1)*sign_side;
            let a=horizon_tap(px,dir*d1,p,v,edge);
            let b=horizon_tap(px,dir*d2,p,v,edge);
            let c=horizon_tap(px,dir*d3,p,v,edge);
            let d=horizon_tap(px,dir*d4,p,v,edge);
            let e=horizon_tap(px,dir*d5,p,v,edge);
            let h=clamp(max(max(a,b),max(max(c,d),e)),edge,1.0);
            let s2=max(0.0,1.0-h*h);
            visibility+=0.5*(proj_n.y*s2+sign_side*proj_n.x*(acos(h)-h*sqrt(s2)));
            bent-=tangent*(sign_side*(h-edge)/3.0);
        }
    }
    let ao=clamp(1.0-(1.0-visibility/3.0)*frame.ao_settings.y,0.0,1.0);
    return vec3<f32>(ao,normalize(bent).xy*0.5+0.5);
}

#else
fn ao_tap(p: vec3<f32>, n: vec3<f32>, t: vec3<f32>, b: vec3<f32>, k: vec3<f32>, inv_radius: f32) -> f32 {
    let s = p + (t * k.x + b * k.y + n * k.z) * frame.ao_settings.x;
    let uv = image_uv(s);
    if (uv.z <= 0.0) { return 0.0; }
    let outside = any(uv.xy < vec2<f32>(0.0)) || any(uv.xy >= vec2<f32>(1.0));
    if (frame.ao_settings.w < 0.5 && outside) {
        return 0.0;
    }
    let z = view_z(vec2<i32>(uv.xy * frame.viewport.xy));
    if (!game_filters()) {
        if (z >= s.z + frame.ao_settings.z) {
            return clamp(frame.ao_settings.x / max(abs(p.z - z), 1e-4), 0.0, 1.0);
        }
        return 0.0;
    }
    // Fade across the receiver bias and the outer reach rather
    // than exposing the outline of every tap on broad planar walls.
    let separation = abs(p.z - z) * inv_radius;
    let range = inverseSqrt(1.0 + separation * separation);
    let penetration = (z - s.z - frame.ao_settings.z) * inv_radius;
    return range * smoothstep(0.0, 0.08, penetration);
}
#endif

fn occlusion(px: vec2<i32>, p: vec3<f32>) -> vec3<f32> {
    // Prefer the closer depth at a silhouette. A clamped neighbour can
    // reconstruct a slightly different position even at the same pixel.
    // Test pixel coordinates before choosing the normal at the boundary.
    if (frame.viewport.x < 2.0 || frame.viewport.y < 2.0) { return vec3<f32>(1.0,0.5,0.5); }
    let r = view_pos(px + vec2<i32>(1, 0)) - p;
    let l = p - view_pos(px - vec2<i32>(1, 0));
    let d = view_pos(px + vec2<i32>(0, 1)) - p;
    let u = p - view_pos(px - vec2<i32>(0, 1));
    var dx = r;
    if (px.x + 1 >= i32(frame.viewport.x) || (px.x > 0 && abs(l.z) < abs(r.z))) {
        dx = l;
    }
    var dy = d;
    if (px.y + 1 >= i32(frame.viewport.y) || (px.y > 0 && abs(u.z) < abs(d.z))) {
        dy = u;
    }
    let normal = cross(dy, dx);
    if (dot(normal,normal) <= 0.0) { return vec3<f32>(1.0,0.5,0.5); }
    var n = normalize(normal);
    if (dot(n, -p) < 0.0) {
        n = -n;
    }
#ifdef HORIZON_AO
    return horizon_ao(px,p,n);
#else
    // The four reference taps each see a full hemisphere kernel.
    // Game filters combine all 16 rotation phases and need only 8 samples.
    let kernel = array<vec3<f32>, 12>(
        vec3<f32>(0.53, 0.18, 0.29), vec3<f32>(-0.41, 0.33, 0.21), vec3<f32>(0.10, -0.62, 0.35),
        vec3<f32>(-0.23, -0.30, 0.64), vec3<f32>(0.71, -0.22, 0.46), vec3<f32>(-0.66, -0.12, 0.52),
        vec3<f32>(0.15, 0.80, 0.41), vec3<f32>(-0.05, 0.12, 0.95), vec3<f32>(0.32, 0.41, 0.72),
        vec3<f32>(-0.48, 0.61, 0.40), vec3<f32>(0.25, -0.36, 0.18), vec3<f32>(-0.18, -0.71, 0.27));
    let pattern = f32((px.x & 3) * 4 + (px.y & 3)) / 16.0;
    let angle = pattern * 6.2831853;
    var taps = 12;
    var t: vec3<f32>;
    if (game_filters()) {
        taps = 8;
        // Rotate in the tangent plane to avoid a collapsed disk at grazing angles.
        let axis = select(vec3<f32>(0.0, 1.0, 0.0), vec3<f32>(1.0, 0.0, 0.0), abs(n.y) > 0.9);
        let tangent = normalize(cross(n, axis));
        t = tangent * cos(angle) + cross(n, tangent) * sin(angle);
    } else {
        let spin = vec3<f32>(cos(angle), sin(angle), 0.0);
        let tv = spin - n * dot(spin, n);
        if (length(tv) > 0.1) {
            t = normalize(tv);
        } else {
            t = normalize(cross(n, vec3<f32>(0.0, 1.0, 0.0)));
        }
    }
    let b = cross(n, t);
    let inv_radius = 1.0 / frame.ao_settings.x;
    // Constant indices keep the kernel out of dynamically indexed local
    // memory. Both modes accumulate the first eight taps in the same order.
    var occluded = 0.0;
    occluded += ao_tap(p, n, t, b, kernel[0], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[1], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[2], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[3], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[4], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[5], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[6], inv_radius);
    occluded += ao_tap(p, n, t, b, kernel[7], inv_radius);
    if (taps > 8) {
        occluded += ao_tap(p, n, t, b, kernel[8], inv_radius);
        occluded += ao_tap(p, n, t, b, kernel[9], inv_radius);
        occluded += ao_tap(p, n, t, b, kernel[10], inv_radius);
        occluded += ao_tap(p, n, t, b, kernel[11], inv_radius);
    }
    let ao = 1.0 - occluded / f32(taps);
    return vec3<f32>(clamp(1.0 - (1.0 - ao * ao) * frame.ao_settings.y, 0.0, 1.0),0.5,0.5);
#endif
}
