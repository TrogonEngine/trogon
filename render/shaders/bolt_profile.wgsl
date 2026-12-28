// Finite line integral, shared by the raster channel and reflected rays.
const BOLT_GLOW = 14.0;

fn bolt_profile(at: vec2<f32>, len: f32, width: f32) -> f32 {
    let w2 = width * width;
    let r2 = at.y * at.y + w2;
    let start = -at.x;
    let to = len - at.x;
    let line = 0.5 * (to * inverseSqrt(r2 + to * to) - start * inverseSqrt(r2 + start * start));
    let edge = max(0.0, 1.0 - abs(at.y) / (BOLT_GLOW * width));
    return line * w2 / r2 * smoothstep(0.0, 0.5, edge);
}
