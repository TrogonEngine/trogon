#include "photometry.wgsl"
#include "area_geometry.wgsl"
#include "tube_geometry.wgsl"
#include "projector.wgsl"
#include "light_image.wgsl"

// The ray buffer omits the raster LTC and terrain grid. Map the original
// row indices to the compact projector records and picture data.
fn lighting_row(i:u32)->vec4<u32> {
    let ground = select(0u,frame.light_extra.x-frame.ground_offset,i>=frame.light_extra.x);
    let at = (rt_coverage[0]>>1u)+4u*(i-4096u-ground);
    return vec4<u32>(rt_coverage[at],rt_coverage[at+1u],rt_coverage[at+2u],rt_coverage[at+3u]);
}

// Local and path records share six image bits beneath the channel mask.
// Panels use the nearest point on their face with an angular blur.
fn ray_projection(k:u32,p:vec3<f32>)->vec3<f32> {
    let light = rt_lights[k];
    let kind = light.direction_type.w;
    let image = u32(kind*65536.0)&63u;
    let delta = light.position_range.xyz-p;
    let distance = max(length(delta),0.0001);
    let dir = delta/distance;
    var gain=1.0;
    if kind<1.5 && (light.cone.w>=0.0 || rt_coverage[0]>1u) {
        gain=projector_gain(light,dir);
    }
    if image==0u || rt_coverage[0]<=1u {return vec3<f32>(gain);}
    var st=vec3<f32>(0.0);
    if kind<1.5 {
        st=projected_coords(light,dir,0.00390625);
    } else {
        let right=light.cone.xyz;
        let up=cross(light.direction_type.xyz,normalize(right))*light.cone.w;
        var uv=vec2<f32>(-dot(delta,right)/dot(right,right),dot(delta,up)/dot(up,up));
        if kind>=4.0 {uv/=max(1.0,length(uv));}
        let blur=0.18*abs(dot(delta,light.direction_type.xyz))/sqrt(length(right)*light.cone.w);
        st=vec3<f32>(clamp(0.5+0.5*uv,vec2<f32>(0.0),vec2<f32>(1.0)),blur);
    }
    return gain*light_image(image,st.xy,st.z,kind<0.5);
}

// The light channels the surface being lit is not in (light_extras.wgsl).
var<private> hit_unshared: u32 = 0u;

// Read a hit's roughness and remember its light channels.
fn take_surface(albedo_w: f32) -> f32 {
    let channels = floor(albedo_w * 0.5);
#ifdef TROGON_LIGHT_EXTRAS
    hit_unshared = u32(channels);
#endif
    return albedo_w - 2.0 * channels;
}

fn hit_shares(unshared: u32) -> bool {
#ifdef TROGON_LIGHT_EXTRAS
    return ((unshared | hit_unshared) & 255u) != 255u;
#else
    return true;
#endif
}

// hit_moon is the second directional light on a ray's hit.
fn hit_moon(p: vec3<f32>, n: vec3<f32>) -> vec3<f32> {
#ifdef TROGON_LIGHT_EXTRAS
    let facing = -dot(n, frame.moon_dir.xyz);
    if (facing <= 0.0 || !any(frame.moon_color.rgb > vec3<f32>(0.0)) || !hit_shares(frame.light_extra.z)) {
        return vec3<f32>(0.0);
    }
    var transmission = 1.0;
    if (frame.light_extra.z & 256u)!=0u {
        transmission = visibility(p+n*0.01,-frame.moon_dir.xyz,RT_FAR,false,frame.light_extra.z & 255u);
    }
    return frame.moon_color.rgb * (facing * moon_cloud_visibility(p) * transmission);
#else
    return vec3<f32>(0.0);
#endif
}

// A secondary hit can be behind the eye. Test the view's resident light
// records in world space, including the tail omitted from raster clusters.
fn local_irradiance(k: u32, p: vec3<f32>, n: vec3<f32>, eye: vec3<f32>) -> vec3<f32> {
#ifdef TROGON_LIGHT_EXTRAS
    if (!hit_shares(shadow_mask(k))) { return vec3<f32>(0.0); }
#endif
    let at = rt_lights[k].position_range;
    let delta = at.xyz - p;
    let d2 = max(dot(delta, delta), 0.0001);
    let shape = rt_lights[k].direction_type;
    let kind = u32(shape.w + 0.5);
    let dir = delta * inverseSqrt(d2);
    var f = d2 / (at.w * at.w);
    var factor = dot(n, dir) / d2;
    if (kind >= 2u) {
        let side = rt_lights[k].cone;
        var front = dot(delta, shape.xyz) < 0.0;
        var polygon: AreaShape;
        var cap: AreaShape;
        var capped = false;
#ifdef TROGON_LIGHT_EXTRAS
        let tube = is_tube(shape.w);
        if (tube) {
            let t = tube_facing(-delta, side.xyz, side.w);
            f = t.past / (at.w * at.w);
            if (f >= 1.0) { return vec3<f32>(0.0); }
            front = true;
            polygon = area_shape(-delta, t.right, t.up, 2u, n, eye);
            capped = t.end_radius > 0.0;
            if (capped) { cap = tube_end(t, n, eye); }
        } else
#endif
        {
            if (!front && (kind & 1u) == 0u) { return vec3<f32>(0.0); }
            let right = side.xyz;
            let up = cross(shape.xyz, normalize(right)) * side.w;
            var uv = vec2<f32>(dot(-delta,right),dot(-delta,up)) / vec2<f32>(dot(right,right),side.w*side.w);
            if (kind >= 4u) {
                uv /= max(length(uv),1.0);
            } else {
                uv = clamp(uv,vec2<f32>(-1.0),vec2<f32>(1.0));
            }
            let off = delta + right * uv.x + up * uv.y;
            f = dot(off,off) / (at.w * at.w);
            if (f >= 1.0) { return vec3<f32>(0.0); }
            polygon = area_shape(-delta, right, up, kind, n, eye);
        }
        // DXIL inlines the polygon integral at each call. Share it across
        // panels, tube strips and the optional end disc.
        let identity = mat3x3<f32>(vec3<f32>(1,0,0),vec3<f32>(0,1,0),vec3<f32>(0,0,1));
        factor = 0.0;
        for (var j=0u; j<select(1u,2u,capped); j++) {
            if (j==1u) { polygon = cap; }
            factor += area_form_factor(identity, polygon, front);
        }
#ifdef TROGON_LIGHT_EXTRAS
        if (tube) { factor = min(factor, 1.0); }
#endif
    } else if (kind == 1u) {
        let cone = rt_lights[k].cone.xy;
        let spot = clamp((dot(-dir, shape.xyz) - cone.x) * cone.y, 0.0, 1.0);
        factor *= spot * spot;
    }
    if (f >= 1.0 || factor <= 0.0) { return vec3<f32>(0.0); }
    let fade = 1.0 - f*f;
    return rt_lights[k].color_shadow.rgb * (factor * fade * fade);
}

fn local_target(k: u32, p: vec3<f32>, n: vec3<f32>, eye: vec3<f32>) -> vec3<f32> {
    let value = local_irradiance(k,p,n,eye);
    if (!any(value>vec3<f32>(0.0))) {return value;}
    return value * ray_projection(k,p);
}

// Sample the same projected strip and visible end disc as local_target.
// The disc's share grows as the strip turns edge-on.
fn tube_point(k: u32, p: vec3<f32>, u: vec2<f32>) -> vec3<f32> {
    let center = rt_lights[k].position_range.xyz;
    let side = rt_lights[k].cone;
    let to = p-center;
    let tube = tube_facing(to,side.xyz,side.w);
    let strip = 4.0*abs(dot(cross(tube.right,tube.up),to))/max(0.0001,length(to));
    let cap = 3.14159265*tube.end_radius*tube.end_radius;
    let sample = u.x*(strip+cap);
    if sample < cap {
        let axis = normalize(tube.end);
        let x = normalize(cross(axis,select(vec3<f32>(1,0,0),vec3<f32>(0,1,0),abs(axis.x)>0.9)));
        let a = 6.2831853*u.y;
        return p-tube.end+sqrt(sample/cap)*tube.end_radius*(cos(a)*x+sin(a)*cross(axis,x));
    }
    let along = (sample-cap)/max(strip,1e-12);
    return center + (2.0*along-1.0)*tube.right + (2.0*u.y-1.0)*tube.up;
}

fn local_visibility(k: u32, p: vec3<f32>, n: vec3<f32>) -> f32 {
    if (light_shadows(k)) {
        let at = rt_lights[k].position_range;
        let origin = p + n * 0.001;
        let tube = is_tube(rt_lights[k].direction_type.w);
        let samples = select(1u,4u,tube);
        var sum = 0.0;
        for(var j=0u;j<samples;j++){
            var beam = at.xyz - origin;
            if tube {
                let uv = vec2<f32>(f32(j)+0.5, f32((3u*j+1u)%4u)+0.5)*0.25;
                beam = tube_point(k,origin,uv)-origin;
            }
            let extent = length(beam);
            if (extent > 0.001) {
                sum += visibility(origin, beam / extent, extent - 0.001, false, shadow_mask(k));
            } else { sum += 1.0; }
        }
        return sum/f32(samples);
    }
    return 1.0;
}

fn reflected_local(k: u32, p: vec3<f32>, n: vec3<f32>, eye: vec3<f32>) -> vec3<f32> {
    let value = local_target(k,p,n,eye);
    if (!any(value>vec3<f32>(0.0))) {return value;}
    return value * local_visibility(k,p,n);
}

fn reflected_ambient(p: vec3<f32>, n: vec3<f32>) -> vec3<f32> {
    var layer = 0;
    var intensity = frame.env.x;
    for (var k = 0u; k < frame.counts.z; k++) {
        let probe = frame.probes[k];
        if (probe.box_min_layer.w > 0.0 && all(p >= probe.box_min_layer.xyz) && all(p <= probe.box_max.xyz)) {
            layer = i32(probe.box_min_layer.w);
            intensity *= probe.center_intensity.w;
            break;
        }
    }
    let env = textureSampleLevel(rt_irradiance, rt_sampler, n, layer, 0.0).rgb * intensity;
    if (frame.gi_min.w > 0.5) {
        let gi = gi_irradiance(p, n);
        return mix(env, gi.rgb, gi.w);
    }
    return env;
}
