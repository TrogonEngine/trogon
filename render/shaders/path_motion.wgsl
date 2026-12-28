// Where an opaque surface was in the last frame. Includers define
// path_moved, the pixel's velocity (motion.wgsl), or zero without one.

struct PathWas {
    at: vec3<f32>,    // as path_reproject
    world: vec3<f32>, // the point itself, at its place then
};

fn path_follow(px: vec2<i32>, p: vec3<f32>, here: PathSurface) -> PathWas {
    let rest = PathWas(path_reproject(p), p);
    let none = PathWas(vec3<f32>(0.0), p);
    if (here.kind != PATH_OPAQUE) { return rest; }
    let v = path_moved(px);
    if (v.w == 0.0) { return rest; }
    if (v.w < 0.0 || v.z <= 0.0) { return none; }
    let size = vec2<f32>(path_full_size(true));
    let half_turn = vec2<f32>(0.5, -0.5);
    let uv = (vec2<f32>(path_global(px)) + 0.5) * frame.viewport.zw + v.xy * half_turn;
    let local = uv * size - vec2<f32>(0.0, f32(path_top()));
    if (any(uv < vec2<f32>(0.0)) || any(uv >= vec2<f32>(1.0)) || local.y < 0.0 || local.y >= f32(path_old_size().y)) { return none; }
    // The last projection's depth terms, from its product with the view.
    let back = path_row(32u);
    let rows = transpose(frame.motion_previous);
    let depth = vec2<f32>(dot(rows[2].xyz, back.xyz), dot(rows[3].xyz, back.xyz));
    let shift = vec2<f32>(rows[2].w, rows[3].w) - depth * back.w;
    let slope = depth.x - v.z * depth.y;
    if (abs(slope) < 1e-10) { return none; }
    let z = (shift.x - v.z * shift.y) / slope;
    if (z <= 0.0) { return none; }
    // The rays of that frame had its own jitter.
    let sample = local - 0.5 + (frame.temporal_jitter.zw - frame.temporal_jitter.xy) * half_turn * size;
    let offset = path_offset(sample, true);
    let eye = path_vec3(60u);
    let axis = path_vec3(69u);
    if (!path_flag(PATH_ORTHO)) { return PathWas(vec3<f32>(local, z), eye + (axis + offset) * z); }
    var world = eye + offset + axis * z;
    // A half float cuts parallel depth into steps of this many metres.
    // Within one, take the plane that the last frame saw there.
    let step = abs(1.0 / slope) * exp2(floor(log2(v.z)) - 11.0);
    let q = min(vec2<i32>(local), path_old_size() - 1);
    let s = path_surface(path_at(path_surfaces(true), 3u, q));
    let gap = dot(here.n, path_position(q, s.z, true) - world);
    if (s.z > 0.0 && abs(gap) <= step) { world += here.n * gap; }
    return PathWas(vec3<f32>(local, z), world);
}
