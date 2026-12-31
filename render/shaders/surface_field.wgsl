// XY slices are bilinearly filtered at mip zero. Clamp to texel centres
// before sampling to keep the adjacent slice out of the filter footprint.
fn field_slice(xy: vec2<f32>, z: f32) -> f32 {
    let row = floor(z / FIELD_COLS);
    let tile = vec2<f32>(z-row*FIELD_COLS,row);
    let uv = (tile*FIELD_SIZE.xy + xy + 0.5) / vec2<f32>(textureDimensions(occlusion_tex,0));
    let bytes = textureSampleLevel(occlusion_tex,material_sampler,uv,0.0).gb;
    return (dot(bytes,vec2<f32>(65280.0,255.0))-32768.0)/64.0;
}

fn field_cells(q: vec3<f32>) -> f32 {
    let p = clamp(q,vec3<f32>(0.0),FIELD_SIZE-1.0);
    let z = min(floor(p.z),FIELD_SIZE.z-2.0);
    return mix(field_slice(p.xy,z),field_slice(p.xy,z+1.0),p.z-z);
}

fn field_distance(world: vec3<f32>) -> f32 {
    let q = (world-FIELD_MIN)/FIELD_CELL;
    let outside = length(q-clamp(q,vec3<f32>(0.0),FIELD_SIZE-1.0));
    if (outside > 0.0) { return outside*FIELD_CELL; }
    return field_cells(q)*FIELD_CELL;
}

// Intersect the grid first. Empty space outside cannot cast a penumbra.
fn field_shadow(world: vec3<f32>, n: vec3<f32>, towards: vec3<f32>) -> f32 {
    if (FIELD_SHADOW_REACH <= 0.0 || dot(towards,towards) < 1e-8) { return 1.0; }
    let d = normalize(towards);
    let p = (world-FIELD_MIN)/FIELD_CELL + n*0.55;
    let safe = select(vec3<f32>(1e-8),d,abs(d) > vec3<f32>(1e-8));
    let a = -p/safe;
    let b = (FIELD_SIZE-1.0-p)/safe;
    let lo = min(a,b);
    let hi = max(a,b);
    var t = max(0.0,max(lo.x,max(lo.y,lo.z)));
    let end_t = min(FIELD_SHADOW_REACH/FIELD_CELL,min(hi.x,min(hi.y,hi.z)));
    var visibility = 1.0;
    for (var i=0; i<48; i++) {
        if (t >= end_t) { break; }
        let dist = field_cells(p + t*d);
        if (dist < 0.08) { return 0.0; }
        visibility = min(visibility,dist/max(t*FIELD_SLOPE,1e-6));
        t += max(0.08,dist*0.8);
    }
    return visibility;
}

// A clear half space has at least the step distance to the nearest
// surface. Estimate local occlusion from deficits along the normal.
fn field_ao(world: vec3<f32>, n: vec3<f32>) -> f32 {
    if (FIELD_AO_REACH <= 0.0) { return 1.0; }
    let p = (world-FIELD_MIN)/FIELD_CELL;
    var blocked = 0.0;
    for (var i=1; i<=5; i++) {
        let t = f32(i)*0.2*FIELD_AO_REACH/FIELD_CELL;
        let q = p+n*t;
        if (all(q>=vec3<f32>(0.0)) && all(q<=FIELD_SIZE-1.0)) {
            blocked += clamp(1.0-field_cells(q)/max(t,1e-6),0.0,1.0);
        }
    }
    return clamp(1.0-0.2*blocked,0.0,1.0);
}
