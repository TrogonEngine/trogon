// The rays of a picture for what is marched instead of rasterized. Include
// frame.wgsl first.

struct ViewRay {
    origin: vec3<f32>, // at the depth of the camera
    dir: vec3<f32>,
    kept: vec2<f32>,   // the part that the view's clip plane leaves
};

// view_kept is the part of a ray, in lengths of dir, that View.Clip leaves.
fn view_kept(origin: vec3<f32>, dir: vec3<f32>) -> vec2<f32> {
    let at = dot(frame.view_clip.xyz, origin) + frame.view_clip.w;
    let turn = dot(frame.view_clip.xyz, dir);
    if (all(frame.view_clip == vec4<f32>(0.0))) { return vec2<f32>(0.0, 1e9); }
    if (turn == 0.0) { return vec2<f32>(0.0, select(-1.0, 1e9, at >= 0.0)); }
    let cross = clamp(-at / turn, -1.0, 1e9);
    return select(vec2<f32>(0.0, cross), vec2<f32>(max(cross, 0.0), 1e9), turn > 0.0);
}

// view_ray is the ray of the pixel that shows point. The rays of an
// orthographic view are parallel.
fn view_ray(point: vec3<f32>) -> ViewRay {
    var out: ViewRay;
    out.origin = frame.camera_pos.xyz;
    if (frame.proj[3].w != 0.0) {
        out.dir = -vec3<f32>(frame.view[0].z, frame.view[1].z, frame.view[2].z);
        out.origin = point - out.dir * dot(out.dir, point - out.origin);
    } else {
        out.dir = normalize(point - out.origin);
    }
    out.kept = view_kept(out.origin, out.dir);
    return out;
}
