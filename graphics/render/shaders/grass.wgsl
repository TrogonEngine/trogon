// Plants that something pushes aside (grass.go). bend_field holds the way
// they lean along X and Z, 1 when flat, now and in the last frame. It wraps
// around, so it moves with the camera without a copy.
// The lower texture half stores centre Y and radius for the same
// contact now and one frame ago. Test each tap before interpolation to
// avoid inventing a contact between two different floors.
fn grass_at(world:vec3<f32>,root:f32,area:vec4<f32>,prior:bool)->vec2<f32>{
    let side = frame.grass_info.z;
    let q = (world.xz-area.xy)*frame.grass_area.z;
    if (any(q < vec2<f32>(0.0)) || any(q >= vec2<f32>(f32(side-1u)))) { return vec2<f32>(0.0); }
    let first = vec2<u32>(q);
    let f = q-vec2<f32>(first);
    var sum = vec2<f32>(0.0);
    for (var i = 0u; i < 4u; i++) {
        let step = vec2<u32>(i&1u,i>>1u);
        let w = select(1.0-f,f,step == vec2<u32>(1u));
        let at = (first+step+frame.grass_info.xy)&vec2<u32>(side-1u);
        let pressure=textureLoad(bend_field,vec2<i32>(at),0);
        let levels=textureLoad(bend_field,vec2<i32>(at+vec2<u32>(0u,side)),0);
        let contact=select(levels.xy,levels.zw,prior);
        let y=area.w+contact.x;
        let gap=max(min(world.y,root)-y,y-max(world.y,root))-contact.y;
        let weight=1.0-smoothstep(0.0,0.14,gap);
        sum+=select(pressure.xy,pressure.zw,prior)*(w.x*w.y*weight);
    }
    return sum;
}

// A blade bends into an arc and keeps its length. It never goes far beyond
// the ground, so a long one lies down from where it is level.
fn grass_lean(lean: vec2<f32>, height: f32) -> vec3<f32> {
    let much = length(lean);
    let curve = min(much,1.0)*material.push.x;
    if (curve < 0.0001) { return vec3<f32>(0.0); }
    let h = clamp(height,0.0,1.0);
    let arc = min(h,1.45/curve);
    let turn = arc*curve;
    let along = (1.0-cos(turn))/curve+(h-arc)*sin(turn);
    let up = sin(turn)/curve+(h-arc)*cos(turn);
    let way = lean/much*along;
    return vec3<f32>(way.x,up-h,way.y);
}

// grass_turn turns a direction with the blade.
fn grass_turn(v: vec3<f32>, lean: vec2<f32>, height: f32) -> vec3<f32> {
    let much = length(lean);
    let turn = min(min(much,1.0)*material.push.x*clamp(height,0.0,1.0),1.45);
    if (turn < 0.0001) { return v; }
    let axis = vec3<f32>(lean.y,0.0,-lean.x)/much;
    return v*cos(turn)+cross(axis,v)*sin(turn)+axis*(dot(axis,v)*(1.0-cos(turn)));
}
