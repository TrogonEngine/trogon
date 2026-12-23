// Sand uses the same world-space vertex and shadow paths as the canyon.
#include "lit_vertex.wgsl"
#include "screen_shadows.wgsl"
#include "sun_shadow.wgsl"

@fragment
fn fs_main(in: LitOut) -> @location(0) vec4<f32> {
    let p = in.world;
    let n = normalize(in.normal);
    let v = normalize(frame.camera_pos.xyz-p);
    let l = -frame.sun_dir.xyz;
    // Superimpose two winding ripple trains. The exposed side advances
    // with the wind. The smooth slip face sheds most of the corrugation.
    let exposed = 1.0-smoothstep(0.04,0.46,n.x);
    let field = 0.5+0.26*sin(0.87*p.x+1.21*p.z)+0.24*sin(1.26*p.x-0.44*p.z);
    let uv = in.uv + vec2<f32>(0.044*sin(0.75*p.z+1.45*p.y)+0.062*field,0.0);
    let drift = frame.wind_phase.x;
    let a = textureSample(normal_tex, material_sampler, uv + vec2<f32>(drift,0.0));
    let b = textureSample(normal_tex, material_sampler,
        vec2<f32>(1.38*uv.x-0.2*uv.y,1.68*uv.y+0.15*uv.x)+vec2<f32>(2.0*drift,0.0));
    let grains = textureSample(base_color_tex, material_sampler, 2.3*in.uv);
    let grain = grains.r - 0.68;
    let ripple = mix(a.xy,b.xy,smoothstep(0.19,0.86,field))*2.0-vec2<f32>(1.0);
    let relief = ripple * material.params.z * mix(0.14,1.0,exposed);
    let detail = normalize(n + vec3<f32>(relief.x,0.0,relief.y));

    // Estimate convexity in metres. Broaden the warm scattering at
    // narrow crests while keeping the same footprint under zoom.
    let dx = dpdx(p);
    let dy = dpdy(p);
    let bend = dot(dpdx(n),dx)/max(dot(dx,dx),1e-7) + dot(dpdy(n),dy)/max(dot(dy,dy),1e-7);
    let crest = smoothstep(0.45,4.5,bend);
    let ao = screen_shadows(in.clip.xy).x;
    let depth = -(frame.view*vec4<f32>(p,1.0)).z;
    let lit = sun_shadow(p,n,depth,shadow_spin(in.clip.xy));

    // Cool diffuse skylight on sheltered slopes, warm bounce on the
    // opposite face. Bias shadows with the smooth geometric normal.
    let sky = vec3<f32>(0.030,0.03,0.046)*(0.51+0.49*detail.y);
    let bounce = vec3<f32>(0.176,0.06,0.017)*pow(max(0.0,0.65+0.6*dot(detail,l)),2.0);
    let ochre = in.color.rgb*material.base_color.rgb;
    let nl = max(0.0,(dot(detail,l)+0.095)/1.095);
    let scatter = (0.036+0.11*crest)*pow(1.0-clamp(dot(n,v),0.0,1.0),2.0);
    let edge = vec3<f32>(0.012,0.006,0.002)*crest;
    let direct = ochre*frame.sun_color.rgb*(0.38*nl+scatter)*lit;
    let base = (sky+bounce)*ao + edge + direct;
    let brightness = 0.92 + 0.16*field + 0.87*grain + 0.22*relief.x;
    return vec4<f32>(base*brightness,1.0);
}
