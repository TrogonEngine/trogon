// overlay_texel is the texel of the scene depth under output pixel p. The
// scene depth has the internal resolution, or with skin diffusion a border
// around the output's pixels.
fn overlay_texel(p: vec2<f32>) -> vec2<i32> {
    if (frame.grade.w > 1.0) { return vec2<i32>(floor(p + (frame.grade.w - 1.0))); }
    return vec2<i32>(floor(p * frame.viewport.xy * frame.output_size.zw));
}

// overlay_hidden reports whether the opaque scene covers reverse-Z depth z
// at output pixel p. The scene depth carries the temporal jitter, so a
// neighbouring texel may be the one that belongs to p: the point is hidden
// only when all of them are nearer, by the share bias of its distance from
// the eye. A lens longer than usual is as much farther away, so its share is
// smaller: the bias keeps its size in the picture. The including shader
// defines overlay_scene, which loads one texel of the scene depth.
fn overlay_hidden(p: vec2<f32>, z: f32, bias: f32) -> bool {
    let last = vec2<i32>(frame.viewport.xy) - vec2<i32>(1);
    let q = overlay_texel(p);
    var far = 1.0;
    for (var y = -1; y <= 1; y++) {
        for (var x = -1; x <= 1; x++) {
            far = min(far, overlay_scene(clamp(q + vec2<i32>(x, y), vec2<i32>(0), last)));
        }
    }
    var share = bias;
    if (frame.proj[3].w == 0.0) { share *= min(1.0, 2.0 / frame.proj[1].y); }
    return far > z * (1.0 + share);
}
