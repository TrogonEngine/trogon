#include "frame.wgsl"
#include "lit_pass.wgsl"
#include "material.wgsl"
#include "mesh.wgsl"
#include "pbr.wgsl"
#include "sky_radiance.wgsl"
#include "rain_ripples.wgsl"
#include "ground.wgsl"
#ifdef TROGON_SEA
#include "sea_shade.wgsl"
#endif

struct OceanOut {
    @builtin(position) @invariant clip: vec4<f32>,
    @location(0) world: vec3<f32>,
    @location(1) normal: vec3<f32>,
    @location(2) water: vec4<f32>,
    @location(3) flow: vec4<f32>,
    @location(4) waterline: f32,
    @location(5) level: f32,
#ifdef TROGON_SEA
    @location(6) rest: vec2<f32>,
#endif
};

@vertex fn vs_main(v: VSIn) -> OceanOut {
    var o: OceanOut;
    let world = world_position(v);
    o.clip = frame.view_proj*world;
    o.world = world.xyz;
    o.normal = v.normal;
    o.water = vec4<f32>(v.uv.x + v.pos.y, 1.0-v.normal.y, v.tangent.x, v.pos.y);
    o.level = v.uv.y;
    // Advect detail with the same water parcel as the geometric wave.
    let wind = material.base_color.xy;
    let across = vec2<f32>(-wind.y, wind.x);
    let local = vec2<f32>(dot(v.tangent.yz,wind),dot(v.tangent.yz,across));
    o.flow = vec4<f32>(local + v.color.xy, v.color.zw);
    o.waterline = v.tangent.w;
#ifdef TROGON_SEA
    o.rest = v.tangent.yz;
#endif
    return o;
}

// Mirror each undisturbed grade using the same plane as its capture.
// The three taps integrate along the stretched wave footprint.
fn reflection_uv(grade:vec3<f32>,flat:vec3<f32>,eye:vec3<f32>,sky:vec3<f32>)->vec2<f32>{
    let level=dot(grade,vec3<f32>(flat.xz,1.0));
    let clip=frame.view_proj*vec4<f32>(flat+vec3<f32>(0.0,level,0.0),1.0);
    let reflected=reflected_direction(-eye,normalize(vec3<f32>(-grade.x,1.0,-grade.y)));
    let delta=(frame.view*vec4<f32>(sky-reflected,0.0)).xy;
    let offset=clip.xy/max(0.001,clip.w)*vec2<f32>(0.5,-0.5)+vec2<f32>(0.112,0.235)*delta;
    return vec2<f32>(0.5)+material.base_color.w*offset;
}

fn river_sample(tex:texture_2d<f32>,grade:vec3<f32>,flat:vec3<f32>,eye:vec3<f32>,sky:vec3<f32>,step_uv:vec2<f32>)->vec4<f32>{
    let uv=reflection_uv(grade,flat,eye,sky);
    let edge=min(uv,vec2<f32>(1.0)-uv);
    let sample=0.5*textureSampleLevel(tex,clamp_sampler,uv,0.0)
              +0.25*textureSampleLevel(tex,clamp_sampler,uv+step_uv,0.0)
              +0.25*textureSampleLevel(tex,clamp_sampler,uv-step_uv,0.0);
    return sample*smoothstep(0.0,0.045,min(edge.x,edge.y));
}

// The cross-section interpolation and endpoint falloff match Surface.
// Signed distance along the reach blends grades around each shared bend.
fn reach_weight(pos:vec2<f32>,ends:vec4<f32>,start:f32,finish:f32)->vec2<f32>{
    let d=ends.zw-ends.xy;
    let t=clamp(dot(pos-ends.xy,d)/max(0.000001,dot(d,d)),0.0,1.0);
    let width=mix(start,finish,t);
    let x=distance(pos,ends.xy+t*d)/max(0.001,width);
    let h=smoothstep(0.0,1.0,(1.0-x)*3.0);
    return vec2<f32>(h/(0.001+x*x),h);
}

@fragment fn fs_main(v: OceanOut) -> @location(0) vec4<f32> {
#ifdef TROGON_LIGHT_EXTRAS
    surface_unshared = frame.effect_masks.x;
#endif
    let p = v.flow.xy / 256.0;
    let t = v.flow.z / 256.0;
    let eye = frame.camera_pos.xyz - v.world;
    let d = length(eye);
    let view = normalize(eye);
    let light = -frame.sun_dir.xyz;
    let wind = material.base_color.xy;
    let across = vec2<f32>(-wind.y,wind.x);

    // Four directional bands. Integer frequencies maintain periodicity
    // across origin shifts. The sampler filters out subpixel wavelengths.
    // At glancing angles avoid blurring horizontal wave detail by the
    // entire projected length of one pixel along the view direction.
    let dx = length(dpdx(p));
    let dy = length(dpdy(p));
    let footprint = max(sqrt(dx*dy),0.34*max(dx,dy));
    let lod = log2(max(0.00001,footprint)*f32(textureDimensions(normal_tex).x));
    let a = textureSampleLevel(normal_tex,material_sampler,p*9.0-vec2<f32>(17.0,2.0)*t,lod+2.6);
    let b = textureSampleLevel(normal_tex,material_sampler,p*21.0+p.yx*vec2<f32>(9.0,-9.0)-vec2<f32>(29.0,-4.0)*t,lod+3.9);
    let c = textureSampleLevel(normal_tex,material_sampler,p*59.0+p.yx*vec2<f32>(-31.0,31.0)-vec2<f32>(43.0,6.0)*t,lod+5.4);
    let mid = b.xy-0.5;
    let fine = c.xy-0.5;
    let chop = textureSampleLevel(normal_tex,material_sampler,p*3.0-vec2<f32>(9.0,1.0)*t,lod+0.65);
    let slopes = (chop.xy-0.5)*0.26+(a.xy-0.5)*0.41 + (mid*0.92+mid.yx*vec2<f32>(-0.39,0.39))*0.32
                 + (fine*0.89+fine.yx*vec2<f32>(0.465,-0.465))*0.21;
    let depth = max(0.0,v.water.x);
#ifdef TROGON_SEA
    let puff = textureSampleLevel(normal_tex,material_sampler,p*vec2<f32>(2.0,4.0)-vec2<f32>(6.0,1.0)*t,lod+1.6).w;
    let water = sea_look(v.rest,depth,mix(0.78,1.24,smoothstep(0.24,0.76,0.66*puff+0.34*chop.w)));
    let crest = water.crest;
#else
    let crest = v.water.y;
#endif
    let strength = v.flow.w*sqrt(material.base_color.z)*(0.81+0.53*smoothstep(0.0,1.2,depth));
    // Short gravity waves bridge the gap between the displaced mesh
    // and the capillary texture. Cull each band by its projected period.
    // Integer cycles in both space and time survive the 256 m/s wraps.
    let phase = vec2<f32>(dot(p,vec2<f32>(167.0,58.0)),dot(p,vec2<f32>(241.0,-128.0)));
    let resolved = vec2<f32>(1.0)-smoothstep(vec2<f32>(0.19),vec2<f32>(0.52),fwidth(phase));
    let wave = cos(6.2831853*(phase-vec2<f32>(266.0,330.0)*t)+chop.xy*3.2)*resolved;
    // Crosswind ripples lose coherence near a breaking front.
    var wavelet = wave;
    if material.alpha.z < 0.0 {
        let group = 0.60*chop.w + 0.40*a.w;
        let modulated = 6.2831853*(phase-vec2<f32>(266.0,330.0)*t)
                        + (chop.xy-0.5)*5.2 + (a.yx-0.5)*2.6 + vec2<f32>(6.2,-4.8)*group;
        wavelet = cos(modulated)*resolved*(0.18+0.71*smoothstep(0.26,0.71,group))
                  * smoothstep(0.02,0.48,depth);
    }
    let local = slopes + wavelet.x*vec2<f32>(0.048,0.017) + wavelet.y*vec2<f32>(0.036,-0.019);
#ifdef TROGON_SEA
    var ripple = -water.slope;
#else
    var ripple = (wind*local.x+across*local.y)*strength;
#endif
    let ground = sample_ground(v.world.xz);
    let rain_rate = max(frame.water_light.y,storm_at(v.world.xz).y);
    if (rain_rate > 0.0 && d < 22.0) {
        let hit = drop_slope(v.flow.xy*2.5, v.flow.z*1.5);
        ripple += hit*(rain_rate*0.074*(1.0-smoothstep(8.0,22.0,d)));
    }
    // Swell laps against a stationary obstacle. Ripple breakup is
    // strongest at contact, tapering into the reflected silhouette.
    let contact = 1.0-smoothstep(0.0,0.85,abs(v.waterline));
    let lap = sin(v.waterline*22.0 - 6.2831853*121.0*t + 5.0*a.w);
    ripple += contact*(0.058*mid + (0.09+0.064*lap)*fine);
    let frozen = smoothstep(0.001,0.019,ground.ice);
    let frost = textureSampleLevel(normal_tex,material_sampler,v.world.xz*0.27,lod+3.0);
    ripple = mix(ripple,(frost.xy-0.5)*0.045,frozen);
    // Patches of wind roughen the capillary waves without moving the
    // underlying swell. Keep these bands in the advected ocean domain.
    let gust = textureSampleLevel(normal_tex,material_sampler,p*vec2<f32>(2.0,4.0)-vec2<f32>(6.0,1.0)*t,lod+1.6);
    let rough = smoothstep(0.24,0.76,0.66*gust.w+0.34*chop.w);
#ifndef TROGON_SEA
    ripple *= mix(0.82,1.62,rough);
#endif
    let n = normalize(normalize(v.normal)+vec3<f32>(ripple.x,0.0,ripple.y));
    let facing = clamp(dot(n,view),0.0,1.0);
#ifdef TROGON_SEA
    // Waves too small to see still tilt the water. Seen at a low angle, what
    // shows is mostly their sides that face the eye, which reflect the sky
    // higher up and less strongly (Bruneton et al. 2010, Real-time Realistic
    // Ocean Lighting using Seamless Transitions from Geometry to BRDF).
    let slant = sqrt(water.variance);
    var sky = reflected_direction(-view,n);
    sky = normalize(vec3<f32>(sky.x,sqrt(sky.y*sky.y+2.2*water.variance),sky.z));
#else
    let sky = reflected_direction(-view,n);
#endif
#ifdef MIRROR_RECEIVER
    // Keep all derivatives, normal maps and displacements identical to
    // the colour pass. No lighting or mirror texture read is needed here.
    let flat=v.world-vec3<f32>(0.0,v.water.w,0.0);
    let coord=reflection_uv(vec3<f32>(0.0),flat,view,sky);
    return vec4<f32>(clamp(coord,vec2<f32>(0.0),vec2<f32>(1.0)),0.0,1.0);
#else
    let sun = clamp(dot(sky,light),0.0,1.0);
    let grazing = pow(1.0-facing,5.0);
#ifdef TROGON_SEA
    let fresnel = 0.021+0.95*pow(1.0-facing,5.0*exp(-2.69*slant))/(1.0+22.7*pow(slant,1.5));
#else
    let fresnel = 0.021+0.91*grazing;
#endif
    let du = dpdx(sky);
    let dv = dpdy(sky);
#ifdef TROGON_SEA
    let angular_span = min(0.6,sqrt(dot(du,du)+dot(dv,dv)+8.0*water.variance));
#else
    let angular_span = sqrt(dot(du,du)+dot(dv,dv));
#endif
    // Match the active sky. Include the broad sunset glow here and
    // evaluate the much narrower sun reflection separately below.
    let sky_ray = normalize(vec3<f32>(sky.x,max(0.001,sky.y),sky.z));
    var horizon = textureSampleLevel(env_specular,clamp_sampler,sky_ray,0,0.8).rgb;
    var reflected = horizon;
    if (frame.daylight.w > 0.0) {
        horizon = daylight_horizon(sun);
        reflected = sky_radiance(v.world.xz,sky_ray,sun,angular_span);
    }
    reflected *= frame.env.x;
    var clear_sky = 1.0;
    let mirror_scale = material.base_color.w;
    if (mirror_scale > 0.0 && frame.camera_pos.w < 0.5) {
        let step_uv=vec2<f32>(0.00075,0.0014+0.0026*grazing);
        let flat=v.world-vec3<f32>(0.0,v.water.w,0.0);
        var coverage=river_sample(base_color_tex,vec3<f32>(0.0),flat,view,sky,step_uv);
        var river=vec4<f32>(0.0);
        var weight=0.0;
        var inside=0.0;
        if material.emissive.w>0.0 {
            let grade=material.scatter;
            let w=reach_weight(v.world.xz,material.dielectric,grade.w,material.emissive.x);
            if w.x>0.0 {
                river+=w.x*river_sample(metal_rough_tex,grade.xyz,flat,view,sky,step_uv);
                weight+=w.x;
                inside=max(inside,w.y);
            }
        }
        if material.emissive.w>1.0 {
            let grade=material.transmission;
            let w=reach_weight(v.world.xz,material.fibre,grade.w,material.emissive.y);
            if w.x>0.0 {
                river+=w.x*river_sample(occlusion_tex,grade.xyz,flat,view,sky,step_uv);
                weight+=w.x;
                inside=max(inside,w.y);
            }
        }
        if material.emissive.w>2.0 {
            let grade=material.surface;
            let w=reach_weight(v.world.xz,material.coating,grade.w,material.emissive.z);
            if w.x>0.0 {
                river+=w.x*river_sample(emissive_tex,grade.xyz,flat,view,sky,step_uv);
                weight+=w.x;
                inside=max(inside,w.y);
            }
        }
        if weight>0.0 {coverage=mix(coverage,river/weight,inside);}
        clear_sky = 1.0 - coverage.a;
        // Clear texels have zero alpha. Bilinear samples are already
        // premultiplied at the edge of a reflected object.
        reflected = reflected*clear_sky + coverage.rgb + coverage.a*frame.air_color.rgb*0.14;
    }
    // Light returning from the seabed loses red wavelengths first.
    let throughput = exp(-vec3<f32>(2.8,1.30,0.85)*depth);
    // Increased transmission near the coast reveals the bed even when
    // a camera looks down into the wake from high above the water.
    let lagoon = exp(-0.52*depth);
    let clear_body = vec3<f32>(0.009,0.073,0.086)+throughput*vec3<f32>(0.033,0.162,0.083)
              + vec3<f32>(0.008,0.114,0.066)*lagoon;
    let extinction = exp(-ground.mud*vec3<f32>(0.85,1.45,2.30)*depth*2.0);
    let body = mix(vec3<f32>(0.147,0.093,0.036),clear_body,extinction);
    let back = clamp(dot(view,-light),0.0,1.0);
#ifdef TROGON_SEA
    // Light passes through the thin tops of waves, green.
    let lift = (v.water.w-v.level)*sea.shape.x;
    let transmission = smoothstep(-0.02,0.55,crest)*smoothstep(-0.05,0.75,lift);
#else
    let transmission = smoothstep(0.01,0.42,crest)*smoothstep(-0.25,0.85,v.water.w-v.level);
#endif
    let scatter = vec3<f32>(0.003,0.19,0.13)*transmission*(0.32+back*back)*extinction;
    let illum = 0.47+0.38*max(0.0,dot(n,light))+0.23*n.y+crest*0.39;
    // Hulls and pilings occlude the water at the contact line. Keep
    // reflection radiance independent of the shadow on the receiver.
    let screen = screen_shadows(v.clip.xy);
    let view_depth = -(frame.view*vec4<f32>(v.world,1.0)).z;
    let spin = shadow_spin(v.clip.xy);
    let direct = glass_shadow(v.world, 0u)*screen.y*sun_shadow(v.world, normalize(v.normal), view_depth, spin);
    let bed_light = mix(1.0,clamp(ground.water.z,0.0,5.0),smoothstep(0.002,0.06,ground.water.y)*lagoon);
    let diffuse = vec3<f32>(0.64*screen.x)+0.36*direct*bed_light;
    let ambient = mix(vec3<f32>(1.0),vec3<f32>(0.085,0.15,0.26),frame.horizon.w);
    var color = mix((body*illum + scatter)*diffuse*ambient,reflected,fresnel);
#ifdef TROGON_SEA
    let blur = 0.0; // the variance below widens the lobe
#else
    // Widen the sun lobe where the finest wind waves fall below a pixel.
    let blur = smoothstep(23.0,145.0,d);
#endif
    // Integrate a wider, dimmer glint when reflected directions span
    // more than the sun disk. Preserve the integrated lobe intensity.
    let variance = angular_span*angular_span/24.0;
    let sharpness = mix(2750.0,235.0,blur);
#ifdef TROGON_SEA
    let focus = 1.0/(1.0+variance*sharpness);
#else
    let focus = 1.0/(1.0+min(0.004,variance)*sharpness);
#endif
    let glitter = pow(sun,sharpness*focus)*focus*mix(19.5,1.27,blur);
    let warm = (frame.sun_color.rgb * direct_gain(frame.effect_masks.x, frame.light_extra.y))*mix(vec3<f32>(1.0,0.79,0.49),vec3<f32>(1.4,1.25,1.04),frame.horizon.w);
    color += direct*clear_sky*warm*(glitter+0.19*pow(sun,80.0))*(0.36+0.64*grazing);

#ifdef TROGON_LIGHT_EXTRAS
    // Integrate the finite tube, including the end facing the water.
    let cluster = clusters[cluster_of(v.clip.xy,view_depth)];
    var budget = select(1024u,frame.pixel_lights,frame.pixel_lights>0u);
    for(var words=cluster.y;words!=0u && budget>0u;words=words&(words-1u)) {
        let word=firstTrailingBit(words);
        for(var bits=light_index[cluster.x+word];bits!=0u && budget>0u;bits=bits&(bits-1u)) {
            let k=word*32u+firstTrailingBit(bits);
            if is_tube(lights[k].direction_type.w) && shares_channel(light_unshared(k)) {
                budget--;
                color+=tube_light(k,v.world,n,view,body*0.25,vec3<f32>(0.02),mix(0.08,0.35,blur),spin,vec3<f32>(0.0)).rgb;
            }
        }
    }
    // The second directional light glitters by the same lobe.
    let moon = clamp(dot(sky,-frame.moon_dir.xyz),0.0,1.0);
    if (moon > 0.0) {
        let path = pow(moon,sharpness*focus)*focus*mix(19.5,1.27,blur)+0.19*pow(moon,80.0);
        color += moon_light(v.world,normalize(v.normal),view_depth,spin)*screen.z*path*(0.36+0.64*grazing);
    }
#endif

    // A cellular sheet tears apart behind the moving compression front.
    let warp = (chop.xy-0.5)*0.22 + (a.xy-0.5)*0.095+(b.xy-0.5)*0.041;
    let froth = textureSampleLevel(normal_tex,material_sampler,p*vec2<f32>(36.0,21.0)-vec2<f32>(9.0,1.0)*t+warp,lod+5.1);
    let bubbles = textureSampleLevel(normal_tex,material_sampler,p*vec2<f32>(121.0,87.0)-vec2<f32>(23.0,-3.0)*t+warp*2.0,lod+6.8);
    let grain = 0.55*froth.w+0.27*bubbles.w+0.18*c.w;
    let lace = clamp(0.63*froth.z+0.56*bubbles.z+0.20*c.z,0.0,1.0);
    let spray = dot(a.xy-0.5, vec2<f32>(0.22,0.18));
    let front = smoothstep(0.25,0.38,crest+0.15*(grain-0.45)+spray);
    let trail = smoothstep(0.17,0.36,v.water.z+0.11*(grain-0.44)-spray);
#ifdef TROGON_SEA
    // Foam is a sheet where water breaks. It opens into lace as it thins,
    // and streaks along the wind. Too far away to see, it is a tint.
    let streak = textureSampleLevel(normal_tex,material_sampler,p*vec2<f32>(4.0,19.0)-vec2<f32>(2.0,0.0)*t+warp*0.5,lod+3.4);
    let fray = 1.5*(lace-0.55)+1.1*(streak.w-0.5)+0.5*(grain-0.5);
    let soft = 0.45+1.6*water.blur;
    let thin = smoothstep(-soft,soft+0.35,water.foam-0.15+fray);
    let thick = smoothstep(0.1,1.5+soft,water.foam+0.5*fray);
    let breaker = max(thin*(0.22+0.4*lace)*(1.0-thick)+thick*(0.66+0.34*lace),trail*(0.065+0.79*lace));
#else
    var breaker = front*(0.54+0.48*lace)+trail*(0.065+0.79*lace);
    if material.alpha.z < 0.0 {
        // Let shallow breaking depend on depth and the direction of the face.
        breaker *= smoothstep(0.42,1.12,depth);
    }
#endif
    // The leading edge follows the beach contour. The swash behind
    // it forms broken parallel ribbons as the water recedes.
    let runup = depth+0.13*(grain-0.48)+0.052*(b.w-0.5)+0.055*mid.x;
    let shore = 1.0-smoothstep(0.0,0.17,runup);
    let shallow = 1.0-smoothstep(0.15,0.86,runup);
    let pulse = sin(18.0*runup+6.2831853*67.0*t+3.1*chop.x+1.4*a.y);
    // Expose the seabed between broken fronts. Keep the foam coverage
    // bounded when both the incoming sheet and the undertow overlap.
    let channels = smoothstep(0.32,0.78,0.48*chop.w+0.32*a.w+0.20*grain);
    let bands = smoothstep(0.13,0.94,pulse);
    let wash = shallow*(0.025+0.54*lace+bands*(0.16+0.32*lace))*(0.32+0.68*channels);
    let fringe = shore*(0.12+0.53*lace+0.15*channels);
    let line = abs(v.waterline-0.077+0.08*lap+0.13*(grain-0.5));
    let flecks = smoothstep(0.28,0.68,grain+0.24*spray+0.09*lap);
    let hull = (1.0-smoothstep(0.0,0.31,line))*(0.04+0.72*lace)*flecks;
    // A simulated pool can be shallow and still. Use advected foam for
    // the moving front and keep procedural swash at the water's edge.
    let surf = 1.0-smoothstep(0.035,0.20,ground.water.y);
    var sheet = fringe+(1.0-fringe)*wash*surf;
    if material.alpha.z<0.0 {
        // Swash follows the actual front of a shoaling crest. The
        // phase-lagged curvature keeps a broken trail on the backwash.
        // Wind ripples only roughen the outline of the moving front.
        let lift = v.water.w-v.level;
        let still_depth = max(0.0,v.water.x-lift);
        let shoreward = dot(normalize(v.normal).xz,wind);
        // Incipient breaking depends on the crest height relative to
        // still water depth. Windward faces drain instead of whitening.
        let relative = (lift + 0.19*crest) / max(0.14,still_depth);
        let loaded = smoothstep(0.17,0.53,relative+0.23*(grain-0.5));
        let facing = smoothstep(-0.068,0.21,shoreward+0.25*crest);
        let steep = loaded * (0.18+0.82*facing);
        let rolling = 1.0-smoothstep(0.40,1.04,still_depth);
        let edge = (1.0-smoothstep(0.001,0.063,runup))*smoothstep(-0.052,0.044,lift);
        let retreat = smoothstep(0.024,0.165,v.water.z)*smoothstep(-0.097,0.039,lift);
        let islands = smoothstep(0.32,0.79,0.39*chop.w+0.33*b.w+0.28*grain);
        // Fine bubbles drift more slowly than the crest. Tear up
        // broad sheets to leave windows of clear water over the rocks.
        let spray_uv = vec2<f32>(p.x+p.y,p.y-p.x)*153.0-vec2<f32>(26.0,-21.0)*t;
        let spume = textureSampleLevel(normal_tex,material_sampler,spray_uv+warp*2.6,lod+7.58);
        let gaps = 0.38*islands+0.29*channels+0.33*spume.w;
        let pockets = smoothstep(0.21,0.91,0.52*lace+0.29*spume.z+0.55*gaps);
        let comb = steep*(0.17+0.83*pockets)*(0.52+0.48*gaps);
        let remnant = retreat*(0.028+0.34*pockets)*(0.18+0.82*gaps);
        sheet = clamp(rolling*(comb+remnant)+edge*(0.05+0.32*pockets),0.0,0.91);
    }
    let foam = clamp(max(ground.film.z*lace,max(hull,max(breaker,sheet))),0.0,1.0);
    let white = ambient*vec3<f32>(0.69,0.87,0.93)*(0.72+0.28*grain)+warm*(0.12+0.8*max(0.0,dot(n,light)));
    color = mix(color, white*diffuse, foam*(1.0-frozen));
    // Keep the underlying water visible at the thin edge. Scattering
    // increases with optical thickness and trapped air in the ice.
    let cover = 1.0-exp(-ground.ice*(14.0+9.0*frost.w)/max(0.25,abs(view.y)));
    let ice_light = vec3<f32>(0.42,0.73,0.79)*diffuse*(ambient+0.17*warm);
    color = mix(color,ice_light*(0.84+0.3*frost.z)+0.12*reflected,cover);
    // Resolve nearby fixtures on the actual displaced surface. Broaden
    // the specular lobe across unresolved capillaries, then transition
    // to diffuse bubbles at the hull and shore.
    if frame.counts.x>0u {
        let alpha = sqrt(0.0049 + min(0.054,variance*3.0) + rough*0.008);
        let water_rough = mix(sqrt(alpha),0.78,foam);
        let pigment = mix(body*0.19,vec3<f32>(0.58,0.69,0.71),foam);
        var layers: Layers;
        color = clustered_lighting(color,v.clip.xy,view_depth,v.world,n,view,pigment,
                                   vec3<f32>(0.021),water_rough,spin,vec4<f32>(0.0),layers);
    }
#ifdef TROGON_SEA
    // The mesh ends here. Meet the sky behind it before it does.
    if (frame.daylight.w <= 0.0) {
        horizon = textureSampleLevel(env_specular,clamp_sampler,normalize(vec3<f32>(-view.x,0.002,-view.z)),0,0.0).rgb;
    }
    color = mix(color, horizon, smoothstep(0.55,0.98,length(v.rest)/sea.shape.y));
#else
    color = mix(color, horizon, smoothstep(120.0,1050.0,d));
#endif
    // Composite against the lit bed already in the colour target. In the
    // last few centimetres the film thins to nothing. Grazing views keep
    // more reflection and a breaking crest scatters even in clear water.
    var opacity = 1.0;
    if material.alpha.z < 0.0 && depth < 3.8 {
        let film = smoothstep(0.001,0.041,depth);
        let path_length = depth/(0.69+0.31*abs(view.y));
        let density = 1.0-exp(-0.71*path_length);
        let veil = clamp(foam*(0.59+0.40*lace)+0.66*fresnel+cover,0.0,1.0);
        // Bright glints remain visible through an otherwise clear film.
        let sheen = smoothstep(0.015,0.24,depth)*(0.09+0.19*grazing+0.10*chop.w);
        let surface = clamp(veil+sheen+0.35*glitter,0.0,1.0);
        opacity = mix(film*(density+(1.0-density)*surface),1.0,smoothstep(0.84,1.92,depth));
        // The shallow column casts less of an ocean tint over warm sand.
        // Retain the reflection of the sky at grazing angles.
        let neutral = vec3<f32>(dot(color,vec3<f32>(0.213,0.715,0.072)));
        let clear = (1.0-smoothstep(0.22,3.8,depth))*(1.0-0.68*fresnel);
        color = mix(color,neutral*vec3<f32>(0.89,1.01,1.04),0.48*clear);

        // The same HDR snapshot that supplies glass carries opaque depth
        // in alpha. Fall back to forward blending when it is unavailable.
        if depth<2.0 && frame.camera_pos.w<0.5 && d<48.0 &&
           all(textureDimensions(rt_reflections)==vec2<u32>(frame.target_size.xy)) {
            let floor_pixel = textureLoad(rt_reflections,vec2<i32>(v.clip.xy),0);
            if floor_pixel.a>0.0 && floor_pixel.a<v.clip.z {
                // Reconstruct the separation along the incident ray. A
                // rock near the surface should barely move, even when the
                // sand behind it is strongly distorted.
                let floor_pos = frame.inv_proj*vec4<f32>(0.0,0.0,floor_pixel.a,1.0);
                let gap = max(0.0,-floor_pos.z/max(1e-6,floor_pos.w)-view_depth);
                let path = min(1.8,min(gap*d/max(0.02,view_depth),depth/max(0.57,view.y)));
                let through = refract(-view,n,0.7502);
                let flat_ray = refract(-view,vec3<f32>(0.0,1.0,0.0),0.7502);
                // Retain a little of the calm interface's apparent lift.
                // Most of the shift follows the local swell and ripples.
                let exit_point = v.world+path*(through-0.83*(flat_ray+view));
                let proj = frame.view_proj*vec4<f32>(exit_point,1.0);
                let uv = proj.xy/max(0.001,proj.w)*vec2<f32>(0.5,-0.5)+0.5;
                let delta = uv*frame.viewport.xy-v.clip.xy;
                let at = v.clip.xy+delta*inverseSqrt(1.0+dot(delta,delta)/1600.0);
                let margin = min(at,frame.viewport.xy-at);
                let inside = smoothstep(0.0,8.0,min(margin.x,margin.y));
                let hit = textureSampleLevel(rt_reflections,clamp_sampler,target_uv(at),0.0);
                // Reject the sky, boats, and the dry side of an outcrop.
                if hit.a>0.0 && hit.a<v.clip.z && inside>0.0 {
                    let relative = (v.clip.z-hit.a)/max(v.clip.z-floor_pixel.a,1e-7);
                    let weight = inside*smoothstep(0.0,0.4,relative)*(1.0-smoothstep(28.0,48.0,d));
                    let trans = exp(-vec3<f32>(0.45,0.13,0.06)*path);
                    let bottom = mix(floor_pixel.rgb,hit.rgb,weight)*trans;
                    // Pin tiny bubbles to the actual rock silhouette. A
                    // rising front entrains air, then leaves broken pockets.
                    let skim = 1.0-smoothstep(0.028,0.22,gap+0.11*(grain-0.5));
                    let churning = smoothstep(0.005,0.115,v.water.w-v.level+0.48*crest+0.28*v.water.z);
                    let air = skim*churning*smoothstep(0.26,0.93,lace+0.22*channels);
                    let water_color = mix(bottom,color,opacity);
                    color = mix(water_color,white*diffuse,0.62*air*(1.0-foam)*film);
                    opacity = 1.0;
                }
            }
        }
    }
    return vec4<f32>(max(color,vec3<f32>(0.0)),opacity);
#endif
}
