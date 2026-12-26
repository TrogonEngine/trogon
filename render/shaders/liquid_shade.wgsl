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
}
fn liquid_reflection(start:vec3<f32>,dir:vec3<f32>)->LiquidReflection{
    var t=max(0.025,liquid.look.x*0.5);
    var a=0.0;
    for(var i=0;i<32;i++){
        let p=start+dir*t;
        let clip=frame.proj*vec4<f32>(p,1.0);
        if clip.w<=0.0 {break;}
        let uv=vec2<f32>(0.5)+vec2<f32>(0.5,-0.5)*clip.xy/clip.w;
        if any(uv<=vec2<f32>(0.0)) || any(uv>=vec2<f32>(1.0)){break;}
        let pixel=vec2<i32>(uv*frame.viewport.xy);
        let hit=textureLoad(liquid_scene,pixel,0);
        let diff=-p.z-liquid_away(pixel,hit.a);
        if diff>=0.0 {
            if diff<max(0.12,t-a+liquid.look.x*2.0) {
                let border=min(uv,1.0-uv);
                let visibility=smoothstep(0.0,0.06,min(border.x,border.y))*(1.0-liquid.look.z);
                let reach=clamp(t-diff/max(-dir.z,1e-5),a,t);
                return LiquidReflection(vec4<f32>(hit.rgb,visibility),reach);
            }
            break;
        }
        a=t;
        t=t*1.14+0.04;
    }
    return LiquidReflection(vec4<f32>(0.0),1e5);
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
#endif

fn liquid_glint(n: vec3<f32>, v: vec3<f32>, l: vec3<f32>, rough: f32) -> f32 {
    let nl = dot(n, l);
    if (nl <= 0.0) { return 0.0; }
    let h = normalize(v + l);
    let a = rough * rough;
    let nh = max(dot(n, h), 0.0);
    let q = nh * nh * (a * a - 1.0) + 1.0;
    let f = 0.02 + 0.98 * pow(1.0 - max(dot(v, h), 0.0), 5.0);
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
    let dx = liquid_edge(here.xyz, liquid_point(pixel + vec2<i32>(1, 0)), liquid_point(pixel - vec2<i32>(1, 0)));
    let dy = liquid_edge(here.xyz, liquid_point(pixel - vec2<i32>(0, 1)), liquid_point(pixel + vec2<i32>(0, 1)));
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
        let d2 = max(dot(d, d), 1e-3);
        let f = d2 / (lights[i].position_range.w * lights[i].position_range.w);
        if (f >= 1.0 || lights[i].direction_type.w > 0.5) { continue; }
        var light = lights[i].color_shadow.rgb * ((1.0 - f * f) * (1.0 - f * f) / d2);
        let slot=lights[i].color_shadow.w;
        if slot<=-2.0 && frame.hair_info.w!=0u {
            if world_trace(frame.hair_info.w,world,d/sqrt(d2),sqrt(d2),true).w<sqrt(d2){continue;}
            light*=fire_through(frame.hair_info.w,u32(-slot-2.0),-d,sqrt(f));
        }
        // The fire centroid illuminates the suspended material. Its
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

    let fresnel = select(0.02 + 0.98 * pow(1.0 - cosine, 5.0),1.0,transmitted<=0.0);
    let ray = reflected_direction(-v, n);
    let sky = textureSampleLevel(env_specular, clamp_sampler, ray, 0, frame.env.z * liquid.look.z).rgb * frame.env.x;
    let mirror=liquid_reflection(here.xyz,reflected_direction(-toward,bent));
    let screen=mirror.screen;
    var reach=mirror.reach;
    var fallback=sky;
    if screen.w<1.0 && frame.hair_info.w!=0u {
        let hit=world_trace(frame.hair_info.w,world+n*0.002,ray,1e5,false);
        reach=min(reach,hit.w);
        if hit.w<1e5 {fallback=mix(hit.rgb,sky,liquid.look.z);}
    }
    var reflected=mix(fallback,screen.rgb,screen.w);
#ifdef LIQUID_VOLUMES
    let medium=ray_medium(world,ray,reach,0.5);
    reflected=mix(reflected,medium.rgb+medium.w*reflected,1.0-liquid.look.z);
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
    return LiquidPixel(vec4<f32>(color, max(foam, smoothstep(0.05, 1.3, depth / liquid.look.x))), clamp(place.z / place.w, 0.0, 1.0));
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
