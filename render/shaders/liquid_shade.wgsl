// Shades the surface of a liquid: what is behind it, bent and dimmed by its
// colour, the sky and the lights that it mirrors, and foam.
#include "frame.wgsl"
#include "lit_pass.wgsl"
#include "liquid_pass.wgsl"
#include "liquid_look.wgsl"
#include "liquid_view.wgsl"
#include "fog.wgsl"
#include "reflection_direction.wgsl"
#include "world_trace.wgsl"
#include "fire_visibility.wgsl"
#include "ltc_fit.wgsl"
#include "area_geometry.wgsl"
#include "tube_geometry.wgsl"
#include "tube_integral.wgsl"

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
    if frame.sun_dir.w>0.0 {
        // A cast shadow can extend well beyond the simulation domain.
        var q=array<vec2<f32>,6>(vec2<f32>(-1,-1),vec2<f32>(1,-1),vec2<f32>(1,1),vec2<f32>(-1,-1),vec2<f32>(1,1),vec2<f32>(-1,1));
        return vec4<f32>(q[i],0.5,1.0);
    }
    return liquid_rect(i);
}

fn liquid_column(pixel:vec2<i32>)->vec4<f32>{
    let size=vec2<f32>(textureDimensions(liquid_thick));
    return textureSampleLevel(liquid_thick,clamp_sampler,(vec2<f32>(pixel)+0.5)*0.5/size,0.0);
}

// Integrate one projected particle spacing across a sheet. The depth
// moment rejects samples from another sheet, preserving gaps and drops.
fn liquid_sheet(pixel:vec2<i32>,away:f32)->vec4<f32>{
    let core=liquid_column(pixel);
    let radius=liquid.look.x;
    let reach=radius*abs(frame.proj[1].y)*frame.viewport.y*0.5/max(away,0.001);
    if core.z>0.85 || reach<1.0 || core.x>3.0*radius || core.x<0.05*radius {return core;}
    let size=vec2<f32>(textureDimensions(liquid_thick));
    let uv=(vec2<f32>(pixel)+0.5)*0.5/size;
    var total=vec2<f32>(0.0);
    var weight=0.0;
    for(var i=0;i<9;i++){
        let offset=vec2<f32>(f32(i%3-1),f32(i/3-1))*(0.145*reach)/size;
        let tap=textureSampleLevel(liquid_thick,clamp_sampler,uv+offset,0.0);
        let w=1.0-smoothstep(radius,2.0*radius,abs(tap.w/max(tap.x,1e-6)-away));
        total+=w*tap.xy;
        weight+=w;
    }
    let amount=smoothstep(2.0,7.0,weight)*(1.0-smoothstep(1.5*radius,3.0*radius,core.x));
    return vec4<f32>(mix(core.xy,total/max(weight,0.001),amount),core.zw);
}

fn liquid_point(pixel: vec2<i32>) -> vec4<f32> {
    let at=clamp(pixel,vec2<i32>(0),vec2<i32>(frame.viewport.xy)-1);
    let d = textureLoad(liquid_depth, at, 0);
    let column=liquid_column(at);
    let ray=liquid_ray(vec2<f32>(pixel)+0.5);
    if column.z>0.85 {
        // Inside, the first sphere is not a surface. Integrate along the
        // ray up to the exit, bounded by the first opaque hit.
        let stop=liquid_away(at,textureLoad(liquid_scene,at,0).a);
        let exit=min(stop, max(2.0*LIQUID_NEAR,column.x/length(ray)));
        return vec4<f32>(ray*exit,1.0);
    }
    if (d <= 0.0) { return vec4<f32>(0.0); }
    let front=LIQUID_NEAR/d;
    // A thin sheet has a coherent centre even when its nearest spheres
    // make separate scallops. Use the chord-weighted mean, rejecting
    // unrelated droplets behind this layer and preserving thick surfaces.
    let r=liquid.look.x;
    let mean=column.w/max(column.x,1e-6);
    let sheet=(1.0-smoothstep(1.5*r,3.5*r,column.x))*(1.0-smoothstep(r,2.5*r,abs(mean-front)));
    return vec4<f32>(ray*mix(front,max(LIQUID_NEAR,mean-0.65*r),sheet),1.0);
}

// Volumes are drawn after water. Keep the distance to the opaque receiver
// as well as the confidence used to blend at the viewport edge.
struct LiquidReflection {
    screen: vec4<f32>,
    reach: f32,
    pixel: vec2<i32>,
}
fn liquid_reflection(start:vec3<f32>,dir:vec3<f32>)->LiquidReflection{
    var t=max(0.025,liquid.look.x*0.5);
    var a=0.0;
    // Projection is linear along the ray. For ordinary reverse-Z views
    // compare clip depths first, reconstructing metres only at crossings.
    // An oblique near plane also depends on the pixel centre.
    let base=frame.proj*vec4<f32>(start,1.0);
    let slope=frame.proj*vec4<f32>(dir,0.0);
    let oblique=any(frame.inv_proj[0].zw!=vec2<f32>(0.0)) || any(frame.inv_proj[1].zw!=vec2<f32>(0.0));
    for(var i=0;i<32;i++){
        let clip=base+slope*t;
        if clip.w<=0.0 {break;}
        let uv=vec2<f32>(0.5)+vec2<f32>(0.5,-0.5)*clip.xy/clip.w;
        if any(uv<=vec2<f32>(0.0)) || any(uv>=vec2<f32>(1.0)){break;}
        let pixel=vec2<i32>(uv*frame.viewport.xy);
        let hit=textureLoad(liquid_scene,pixel,0);
        var diff=-1.0;
        if hit.a>0.0 && (oblique || hit.a*clip.w>=clip.z) {
            diff=-(start.z+dir.z*t)-liquid_away(pixel,hit.a);
        }
        if diff>=0.0 {
            if diff<max(0.12,t-a+liquid.look.x*2.0) {
                let border=min(uv,1.0-uv);
                let visibility=smoothstep(0.0,0.06,min(border.x,border.y))*(1.0-liquid.look.z);
                let reach=clamp(t-diff/max(-dir.z,1e-5),a,t);
                return LiquidReflection(vec4<f32>(hit.rgb,visibility),reach,pixel);
            }
            break;
        }
        a=t;
        t=t*1.14+0.04;
    }
    return LiquidReflection(vec4<f32>(0.0),1e5,vec2<i32>(0));
}

// The difference to the side where the surface goes on.
fn liquid_edge(here: vec3<f32>, a: vec4<f32>, b: vec4<f32>) -> vec3<f32> {
    let da = a.xyz - here;
    let db = here - b.xyz;
    if (a.w == 0.0 && b.w == 0.0) { return vec3<f32>(0.0); }
    if (b.w == 0.0 || (a.w > 0.0 && abs(da.z) < abs(db.z))) { return da; }
    return db;
}

fn liquid_sun(p: vec3<f32>, away: f32) -> f32 {
    var c = 0u;
    while (c < frame.counts.y && away > frame.cascade_splits[c]) { c++; }
    if (frame.sun_dir.w <= 0.0 || c >= frame.counts.y) { return 1.0; }
    let clip = frame.cascades[c] * vec4<f32>(p, 1.0);
    let uv = vec2<f32>(0.5 + 0.5 * clip.x, 0.5 - 0.5 * clip.y);
    if (any(uv < vec2<f32>(0.0)) || any(uv > vec2<f32>(1.0)) || clip.z < 0.0 || clip.z > 1.0) { return 1.0; }
    return textureSampleCompareLevel(shadow_map, shadow_sampler, uv, i32(c), clip.z + frame.shadow.y);
}

#ifdef LIQUID_VOLUMES
#include "liquid_volume_pass.wgsl"
#include "plume_sample.wgsl"
#include "plume_lit.wgsl"
#include "ray_medium.wgsl"

// Expand each oriented box by the footprint at its farthest corner.
// A thin emitter can lie between samples even when the centre ray misses.
// Transform the expansion separately along each grid axis for scaled volumes.
fn liquid_volume_samples(here:vec3<f32>, bent:vec3<f32>, to_world:mat3x3<f32>, spread:f32)->u32 {
    let eye = normalize(here);
    let origin = frame.camera_pos.xyz + to_world * here;
    let ray = to_world * reflected_direction(eye, bent);
    let half_pixel = length(frame.viewport.zw / vec2<f32>(frame.proj[0].x,frame.proj[1].y));
    let shift = min(liquid.look.x * 0.5, length(here) * half_pixel / max(0.001, -dot(eye,bent)-half_pixel));
    // The normal perturbation rotates the reflected direction twice as far.
    let cone = half_pixel + 1.14 * spread;
    var samples = 1u;
#ifdef LIQUID_SINGLE
    let volume_count=1u;
#else
    let volume_count=plumes.count.x;
#endif
    for (var i = 0u; i < volume_count; i++) {
        // Padding outside the occupied bricks can be large in baked
        // simulations. It must not promote a clear ray to four samples.
        let bounds = plumes.items[i].occupied.xyz;
        let lower = vec3<f32>(bounds & vec3<u32>(65535u));
        let upper = select(vec3<f32>(bounds >> vec3<u32>(16u)), plumes.items[i].lattice.xyz, bounds.x == 0u);
        let size = upper - lower;
        let mid = 0.5 * size;
        let farthest = distance(origin,plume_place(i,lower+mid)) + dot(mid,vec3<f32>(plumes.items[i].range.w));
        let cells = vec3<f32>(length(plumes.items[i].from_packet[0].xyz),
                              length(plumes.items[i].from_packet[1].xyz),
                              length(plumes.items[i].from_packet[2].xyz));
        let pad = cells * (shift + cone * farthest);
        let local = plume_cells(i,origin) - lower;
        let dir = plume_turned(i,ray);
        let inv = 1.0 / select(dir,vec3<f32>(1e-8),abs(dir)<vec3<f32>(1e-8));
        let a = (-pad-local)*inv;
        let b = (size+pad-local)*inv;
        let lo = min(a,b);
        let hi = max(a,b);
        if max(max(lo.x,lo.y),max(0.0,lo.z)) <= min(min(hi.x,hi.y),hi.z) {
            // A narrow luminous sheet can fit entirely in the footprint.
            // Larger volumes also stratify the four rays along their depth.
            if any(plumes.items[i].emission > vec4<f32>(0.0)) && any(size < 8.0 * pad) { return 8u; }
            samples = 4u;
        }
    }
    return samples;
}
#endif

// Resolve hard transitions in the opaque image without supersampling a
// uniform reflection. Compare HDR radiance before applying the Fresnel term.
fn liquid_detail(m: LiquidReflection) -> bool {
    if m.screen.w <= 0.0 { return false; }
    let hi = vec2<i32>(frame.viewport.xy)-1;
    let c = m.screen.rgb;
    let threshold = 0.04 * max(dot(c,c),0.01);
    for (var k=0u;k<4u;k++) {
        let side = select(-1,1,(k & 1u) != 0u);
        let step = select(vec2<i32>(side,0),vec2<i32>(0,side),k>=2u);
        let q = clamp(m.pixel+step,vec2<i32>(0),hi);
        let diff = textureLoad(liquid_scene,q,0).rgb-c;
        if dot(diff,diff) > threshold {return true;}
    }
    return false;
}

// Intersect each subpixel camera ray with the local water plane. Use
// opposite pairs so a flat mirror stays centred without temporal jitter.
// Each ray has its own opaque stop, including when the flame is offscreen.
fn liquid_mirror(pixel: vec2<f32>, here: vec3<f32>, bent: vec3<f32>, to_world: mat3x3<f32>) -> vec3<f32> {
    let adaptive = liquid.look.w < 0.0;
    var count = u32(max(1.0,liquid.look.w));
    // One sample per row and column. Pair the first half with the
    // opposite half of the pixel, at different depths along the march.
    var taps = array<vec2<f32>, 4>(
        vec2<f32>(1, 3), vec2<f32>(3, -7), vec2<f32>(5, 5), vec2<f32>(7, -1));
    // Limit the angular footprint of this small kernel. The environment
    // mip and the roughness fade still handle broader scattering.
    let spread = min(0.02, liquid.look.z * liquid.look.z);
    var centre: LiquidReflection;
    if adaptive {
#ifdef LIQUID_VOLUMES
        count = liquid_volume_samples(here,bent,to_world,spread);
#endif
        if count == 1u {
            centre = liquid_reflection(here,reflected_direction(normalize(here),bent));
            if liquid_detail(centre) { count = 4u; }
        }
    }
    let axis = select(vec3<f32>(1,0,0), vec3<f32>(0,1,0), abs(bent.x)>0.9);
    let up = normalize(cross(bent, axis));
    let right = cross(up, bent);
    var total = vec3<f32>(0.0);
    for (var i = 0u; i < count; i++) {
        var p = here;
        var normal = bent;
        if count > 1u {
            var offset = taps[i % 4u] * 0.0625;
            if count == 4u {
                offset = select(vec2<f32>(3, 1), vec2<f32>(-1, 3), i % 2u == 1u) * 0.125;
            }
            if i >= count / 2u { offset = -offset; }
            let eye = liquid_ray(pixel + offset);
            let depth = dot(here, bent) / min(dot(eye, bent), -1e-5);
            // Do not step over a sheet edge at grazing angles.
            let delta = eye * depth - here;
            p += delta * min(1.0, 0.5 * liquid.look.x / max(length(delta), 1e-6));
            normal = normalize(bent + (right * offset.x - up * offset.y) * (0.8 * spread));
        }
        let dir = reflected_direction(normalize(p), normal);
        let ray = to_world * dir;
        let world = frame.camera_pos.xyz + to_world * p;
        let sky = textureSampleLevel(env_specular, clamp_sampler, ray, 0, frame.env.z * liquid.look.z).rgb * frame.env.x;
        var mirror = centre;
        if !adaptive || count > 1u { mirror = liquid_reflection(p,dir); }
        var reach = mirror.reach;
        var fallback = sky;
        if mirror.screen.w < 1.0 && frame.hair_info.w != 0u {
            let hit = world_trace(frame.hair_info.w, world + to_world * bent * 0.002, ray, 1e5, false);
            reach = min(reach, hit.w);
            if hit.w < 1e5 { fallback = mix(hit.rgb, sky, liquid.look.z); }
        }
        var reflected = mix(fallback, mirror.screen.rgb, mirror.screen.w);
#ifdef LIQUID_VOLUMES
        let phase = (f32(i) + 0.5) / f32(count);
        let medium = ray_medium(world, ray, reach, phase);
        reflected = mix(reflected, medium.rgb + medium.w * reflected, 1.0 - liquid.look.z);
#endif
        total += reflected;
    }
    return total / f32(count);
}

fn liquid_glint(n: vec3<f32>, v: vec3<f32>, l: vec3<f32>, rough: f32) -> f32 {
    let nl = dot(n, l);
    if (nl <= 0.0) { return 0.0; }
    let h = normalize(v + l);
    let a = rough * rough;
    let nh = max(dot(n, h), 0.0);
    let q = nh * nh * (a * a - 1.0) + 1.0;
    let f = 0.02 + 0.98 * pow(1.0 - clamp(dot(v, h), 0.0, 1.0), 5.0);
    return min(a * a / max(q * q, 1e-9) * f * 0.25 * nl / max(max(dot(n, v), nl), 0.1), 60.0);
}

fn liquid_hash(p: vec3<f32>) -> vec3<f32> {
    let q = vec3<f32>(dot(p, vec3<f32>(127.1, 311.7, 74.7)), dot(p, vec3<f32>(269.5, 183.3, 246.1)), dot(p, vec3<f32>(113.5, 271.9, 124.6)));
    return fract(sin(q) * 43758.547);
}

// Bubbles of uneven size: the distance to the nearest of scattered points.
fn liquid_bubbles(p: vec3<f32>) -> f32 {
    let base = floor(p);
    var best = 1.0;
    for (var k = 0; k < 27; k++) {
        let c = base + vec3<f32>(vec3<i32>(k % 3, (k / 3) % 3, k / 9) - 1);
        let d = c + liquid_hash(c) - p;
        best = min(best, dot(d, d));
    }
    return sqrt(best);
}

struct LiquidPixel {
    @location(0) color: vec4<f32>,
    // What is drawn later sorts against the surface, as if it were solid.
    @builtin(frag_depth) depth: f32,
};

fn liquid_cast(pixel:vec2<i32>,z:f32)->vec3<f32>{
    let white=vec3<f32>(1.0);
    if frame.sun_dir.w<=0.0 || z<=0.0 {return white;}
    let ndc=(vec2<f32>(pixel)+0.5)*frame.viewport.zw*vec2<f32>(2,-2)+vec2<f32>(-1,1);
    let p=frame.inv_view_proj*vec4<f32>(ndc,z,1.0);
    let world=p.xyz/p.w;
    let coord=liquid_light_coord(world);
    if any(abs(coord.xy)>vec2<f32>(1.0)){return white;}
    let uv=vec2<f32>(0.5)+vec2<f32>(0.5,-0.5)*coord.xy;
    let moments=textureSampleLevel(liquid_shadow,clamp_sampler,uv,0.0).xy;
    if moments.x<1e-5 {return white;}
    // Clip the estimated interval at the receiver, avoiding shadows
    // above the water. Only dim the available direct light.
    let depth=clamp(coord.z-moments.y/moments.x+0.5*moments.x,0.0,moments.x);
    let through=exp(-(liquid.absorb.rgb+liquid.absorb.w)*depth);
    let light=frame.sun_color.rgb;
    let share=light/(light+vec3<f32>(0.15+frame.sun_color.w));
    return white-(white-through)*share*liquid_sun(world,liquid_away(pixel,z));
}

fn liquid_surface(pixel: vec2<i32>, here: vec4<f32>) -> vec4<f32> {
    let east=liquid_point(pixel + vec2<i32>(1, 0));
    let west=liquid_point(pixel - vec2<i32>(1, 0));
    let north=liquid_point(pixel - vec2<i32>(0, 1));
    let south=liquid_point(pixel + vec2<i32>(0, 1));
    let dx = liquid_edge(here.xyz,east,west);
    let dy = liquid_edge(here.xyz,north,south);
    // Where the surface continues, neighbouring particles fill the
    // footprint even if the frontmost sphere covers only a sliver.
    let rim=min(min(east.w,west.w),min(north.w,south.w))==0.0;
    var coverage=1.0;
    if rim {coverage=textureLoad(liquid_coverage,pixel,0).r;}
    var side = cross(dx, dy);
    // When one particle covers several pixels, a one-pixel gradient
    // resolves the tessellation of its cap. Estimate a centred slope
    // over its footprint, rejecting both holes and depth discontinuities.
    let pixels=i32(clamp(0.5*liquid.look.x*frame.proj[1].y*frame.viewport.y/max(-here.z,0.001),1.0,12.0));
    if pixels>1 {
        let ax=vec2<i32>(pixels,0);
        let ay=vec2<i32>(0,pixels);
        let r=liquid_point(pixel+ax);
        let l=liquid_point(pixel-ax);
        let a=liquid_point(pixel-ay);
        let b=liquid_point(pixel+ay);
        let delta=max(abs(r.z+l.z-2.0*here.z),abs(a.z+b.z-2.0*here.z));
        if min(min(r.w,l.w),min(a.w,b.w))>0.0 && delta<liquid.look.x {
            let wide=cross(r.xyz-l.xyz,a.xyz-b.xyz);
            if dot(wide,wide)>1e-20 {side=wide;}
        }
    }
    let toward = normalize(-here.xyz); // to the eye
    var bent = toward;
    if (dot(side, side) > 1e-20) { bent = normalize(side); }
    if (dot(bent, toward) < 0.0) { bent = -bent; }
    // The rim of a sphere would mirror and bend like nothing else around it.
    let lean = 0.25;
    if (dot(bent, toward) < lean) { bent = normalize(bent + toward * (lean - dot(bent, toward))); }
    return vec4<f32>(bent, coverage);
}

#include "liquid_history.wgsl"

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> LiquidPixel {
    let pixel = vec2<i32>(pos.xy);
    let here = liquid_point(pixel);
    if (here.w == 0.0) {
        if frame.sun_dir.w<=0.0 {discard;}
        let back=textureLoad(liquid_scene,pixel,0);
        let trans=liquid_cast(pixel,back.a);
        if all(trans>=vec3<f32>(0.9999)){discard;}
        return LiquidPixel(vec4<f32>(back.rgb*trans,1.0),min(1.0,back.a*1.001));
    }
    let surface = liquid_surface(pixel,here);
    let bent = surface.xyz;
    let coverage = surface.w;
    let toward = normalize(-here.xyz);
    let thick=liquid_sheet(pixel,-here.z);
    let submerged=thick.z>0.85;
    let depth=select(thick.x,min(thick.x,length(here.xyz)),submerged);

    let to_world = transpose(mat3x3<f32>(frame.view[0].xyz, frame.view[1].xyz, frame.view[2].xyz));
    let n = to_world * bent;
    let v = to_world * toward;
    let world = frame.camera_pos.xyz + to_world * here.xyz;

    // Reverse the index ratio at an exit, including total internal reflection.
    let cosine = dot(bent, toward);
    let eta = select(0.7502,1.0/0.7502,submerged);
    let transmitted=1.0-eta*eta*(1.0-cosine*cosine);
    let k = sqrt(max(0.0,transmitted));
    let into = -eta * toward + (eta * cosine - k) * bent;
    // A thin stream bends light on its way out too, and shows what is far aside.
    let through = here.xyz + into * min(depth + 0.3 * exp(-4.0 * depth), 1.5);
    let clip = frame.proj * vec4<f32>(through, 1.0);
    var behind_uv = clamp(vec2<f32>(0.5 + 0.5 * clip.x / clip.w, 0.5 - 0.5 * clip.y / clip.w), vec2<f32>(0.0), vec2<f32>(1.0));
    var behind = vec2<i32>(behind_uv * (frame.viewport.xy - 1.0));
    // Not what stands in front of the liquid.
    if (liquid_away(behind, textureLoad(liquid_scene, behind, 0).a) < -here.z) { behind = pixel; }
    let original=textureLoad(liquid_scene,behind,0);
    let scene=original.rgb*liquid_cast(behind,original.a);

    let ambient = textureSampleLevel(env_irradiance, clamp_sampler, vec3<f32>(0.0, 1.0, 0.0), 0, 0.0).rgb * frame.env.x;
    let sunlit = liquid_sun(world, -here.z);
    let l = -frame.sun_dir.xyz;
    let sun = frame.sun_color.rgb * sunlit;
    var glint = sun * liquid_glint(n, v, l, liquid.look.z);
    var lamp = vec3<f32>(0.0);
    for (var i = 0u; i < min(frame.counts.x, 8u); i++) {
        let d = lights[i].position_range.xyz - world;
        if is_tube(lights[i].direction_type.w) {
            let axis = lights[i].cone;
            let t = tube_facing(-d,axis.xyz,axis.w);
            let reach = lights[i].position_range.w;
            let fade = t.past/(reach*reach);
            if fade<1.0 {
                let integral = tube_integral(t,-d,n,v,max(liquid.look.z,0.045));
                let incoming = lights[i].color_shadow.rgb*(1.0-fade*fade)*(1.0-fade*fade);
                glint += incoming*(0.02*integral.y+0.98*integral.z);
                lamp += incoming*(0.25*integral.x);
            }
            continue;
        }
        let d2 = max(dot(d, d), 1e-3);
        let f = d2 / (lights[i].position_range.w * lights[i].position_range.w);
        if (f >= 1.0 || lights[i].direction_type.w > 0.5) { continue; }
        var light = lights[i].color_shadow.rgb * ((1.0 - f * f) * (1.0 - f * f) / d2);
        let slot=lights[i].color_shadow.w;
        if !any(light>vec3<f32>(0.0)) { continue; }
        if slot<=-2.0 && frame.hair_info.w!=0u {
            if world_trace(frame.hair_info.w,world,d/sqrt(d2),sqrt(d2),true).w<sqrt(d2){continue;}
            light*=fire_through(frame.hair_info.w,u32(-slot-2.0),-d,sqrt(f));
        }
        // The fire lights illuminate the suspended material. Their
        // specular image comes from the actual plume along the mirror ray.
        if slot > -2.0 {
            glint += light * liquid_glint(n, v, d / sqrt(d2), max(liquid.look.z, 0.1));
        }
        lamp += light * 0.25;
    }
    let up = 0.5 + 0.5 * n.y;
    let soft = ambient * (0.35 + 0.65 * up) + sun * (0.25 + 0.35 * max(dot(n, l), 0.0)) + lamp;
    let clear = exp(-liquid.absorb.rgb * depth);
    let milk = 1.0 - exp(-liquid.absorb.w * depth);
    let refracted = mix(scene * clear, liquid.body.rgb * soft, milk);

    let fresnel = select(0.02 + 0.98 * pow(1.0 - clamp(cosine, 0.0, 1.0), 5.0),1.0,transmitted<=0.0);
#ifdef LIQUID_VOLUMES
#ifdef LIQUID_PRECOMPUTED
    let reflected = textureLoad(liquid_history,pixel,0).rgb;
#else
    let reflected = liquid_mirror(pos.xy, here.xyz, bent, to_world);
#endif
#else
    let reflected = liquid_mirror(pos.xy, here.xyz, bent, to_world);
#endif
    var color = mix(refracted, reflected, fresnel) + glint;
    if submerged {
        color=mix(mix(scene,reflected,fresnel)*clear,liquid.body.rgb*soft,milk);
    }

    // Bubbles break up the edge of foam.
    let froth = 1.0 - exp(-thick.y / max(liquid.look.x, 1e-4) * 0.9);
    let foam = smoothstep(0.1, 0.9, froth + (liquid_bubbles(world * 45.0) - 0.5) * 0.35 * froth);
    color = mix(color, 0.86 * soft * 1.25, foam * 0.92);

    let mist = fog_cover(-v, length(here.xyz));
    if (frame.fog.x > 0.0) { color = mix(color, fog_light(-v), mist); }
    // The thin rim of a puddle fades out.
    let place = frame.proj * here;
    return LiquidPixel(vec4<f32>(color, coverage*max(foam, smoothstep(0.05, 1.3, depth / liquid.look.x))), clamp(place.z / place.w, 0.0, 1.0));
}

// The same surface for the depth that fog, focus and particles read, where
// that is not the depth the colour pass wrote.
@fragment
fn fs_depth(@builtin(position) pos: vec4<f32>) -> @builtin(frag_depth) f32 {
    let here = liquid_point(vec2<i32>(pos.xy));
    if (here.w == 0.0) { discard; }
    let place = frame.proj * here;
    return clamp(place.z / place.w, 0.0, 1.0);
}
