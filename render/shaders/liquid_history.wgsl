#ifdef LIQUID_VOLUMES
// The reflected image lies behind the local water plane. Move that
// plane with the particle beneath the pixel, and the reflected point
// with the emitter. Project the virtual image from the previous camera
// to find the old reflection and its expected water depth.
fn liquid_reproject(pixel: vec2<i32>, p: vec3<f32>, n: vec3<f32>, ray: vec3<f32>, current: vec3<f32>) -> vec4<f32> {
    var which = 16u;
    var nearest = 1e6;
    var centre = 0.0;
    for (var i = 0u; i < plumes.count.x; i++) {
        if (all(plumes.items[i].emission == vec4<f32>(0.0))) { continue; }
        let span = max(plume_span(i,p,ray),vec2<f32>(0.0));
        if (span.x < span.y && span.x < nearest) {
            nearest = span.x;
            centre = 0.5 * (span.x + span.y);
            which = i;
        }
    }
    // A zero distance invalidates cells outside the emitting footprint.
    if (which == 16u) { return vec4<f32>(current,0.0); }
    let depth = distance(p,frame.camera_pos.xyz);
    let fresh = vec4<f32>(current,depth);
    if (liquid_previous.eye.w <= 0.0) { return fresh; }
    let st = plume_cells(which,p + ray*centre) / plumes.items[which].lattice.xyz;
    let hit = liquid_previous.emitters[which] * vec4<f32>(st,1.0);
    if (hit.w == 0.0) { return fresh; }
    let particle = textureLoad(liquid_coverage,pixel,0);
    let plane = p - particle.yzw * liquid_previous.flow.x;
    let mirrored_point = hit.xyz - n * (2.0 * dot(hit.xyz-plane,n));
    let old_ray = mirrored_point - liquid_previous.eye.xyz;
    let den = dot(old_ray,n);
    if (den >= -1e-5) { return fresh; }
    let fraction = dot(plane-liquid_previous.eye.xyz,n) / den;
    if (fraction <= 0.0 || fraction >= 1.0) { return fresh; }
    let expected = fraction * length(old_ray);
    let clip = liquid_previous.projection * vec4<f32>(mirrored_point,1.0);
    if (clip.w <= 0.0) { return fresh; }
    let q = (0.5 + vec2<f32>(0.5,-0.5) * clip.xy/clip.w) * frame.viewport.xy - 0.5;
    if (any(q < vec2<f32>(0.0)) || any(q >= frame.viewport.xy-1.0)) { return fresh; }
    // Validate the four contributors separately. A newly uncovered
    // reflection beside a stone must not pull in its neighbour's colour.
    let base = vec2<i32>(floor(q));
    var sum = vec3<f32>(0.0);
    var weight = 0.0;
    let tolerance = max(0.4*liquid.look.x,0.002*expected);
    for (var k = 0; k < 4; k++) {
        let d = vec2<i32>(k%2,k/2);
        let previous = textureLoad(liquid_history,base+d,0);
        if (previous.w <= 0.0 || abs(previous.w-expected) > tolerance) { continue; }
        let taps = 1.0-abs(fract(q)-vec2<f32>(d));
        let w = taps.x*taps.y;
        sum += w*previous.rgb;
        weight += w;
    }
    if (weight < 0.45) { return fresh; }
    let old = sum/weight;
    let peak = max(max(current.r,current.g),current.b);
    let delta = abs(current-old);
    let disagreement = max(max(delta.r,delta.g),delta.b)/max(peak,1e-4);
    let keep = liquid_previous.eye.w * weight * (1.0-smoothstep(0.12,0.5,disagreement));
    return vec4<f32>(mix(current,old,keep),depth);
}
#endif

@fragment
fn fs_liquid_history(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
#ifdef LIQUID_VOLUMES
    let pixel = vec2<i32>(pos.xy);
    let here = liquid_point(pixel);
    if (here.w == 0.0) { discard; }
    let bent = liquid_surface(pixel,here).xyz;
    let to_world = transpose(mat3x3<f32>(frame.view[0].xyz,frame.view[1].xyz,frame.view[2].xyz));
    let current = liquid_mirror(pos.xy,here.xyz,bent,to_world);
    let p = frame.camera_pos.xyz + to_world*here.xyz;
    let dir = to_world*reflected_direction(normalize(here.xyz),bent);
    return liquid_reproject(pixel,p,to_world*bent,dir,current);
#else
    return vec4<f32>(0.0);
#endif
}
