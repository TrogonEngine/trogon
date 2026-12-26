// The glow of a 2D scene: one triangle over the target, which makes the
// picture half as large (fs_down), adds a blurred smaller one to a larger one
// (fs_up), or adds the result to the view (fs_out). Feature key: LINEAR_OUT.

@group(0) @binding(0) var source: texture_2d<f32>;
@group(0) @binding(1) var source_sampler: sampler;

struct GlowOut {
    @builtin(position) clip: vec4<f32>,
    @location(0) uv: vec2<f32>,
};

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> GlowOut {
    let uv = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
    var out: GlowOut;
    out.clip = vec4<f32>(uv.x * 2.0 - 1.0, 1.0 - uv.y * 2.0, 0.0, 1.0);
    out.uv = uv;
    return out;
}

fn at(uv: vec2<f32>, x: f32, y: f32) -> vec3<f32> {
    return textureSampleLevel(source, source_sampler, uv + vec2<f32>(x, y) / vec2<f32>(textureDimensions(source)), 0.0).rgb;
}

// Thirteen texels as five overlapping boxes, so that small lights do not
// flicker as they move.
@fragment
fn fs_down(in: GlowOut) -> @location(0) vec4<f32> {
    let u = in.uv;
    var c = (at(u, -1.0, -1.0) + at(u, 1.0, -1.0) + at(u, -1.0, 1.0) + at(u, 1.0, 1.0)) * 0.125;
    c += at(u, 0.0, 0.0) * 0.125;
    c += (at(u, -2.0, -2.0) + at(u, 2.0, -2.0) + at(u, -2.0, 2.0) + at(u, 2.0, 2.0)) * 0.03125;
    c += (at(u, 0.0, -2.0) + at(u, -2.0, 0.0) + at(u, 2.0, 0.0) + at(u, 0.0, 2.0)) * 0.0625;
    return vec4<f32>(c, 1.0);
}

fn tent(u: vec2<f32>) -> vec3<f32> {
    var c = at(u, 0.0, 0.0) * 4.0;
    c += (at(u, -1.0, 0.0) + at(u, 1.0, 0.0) + at(u, 0.0, -1.0) + at(u, 0.0, 1.0)) * 2.0;
    c += at(u, -1.0, -1.0) + at(u, 1.0, -1.0) + at(u, -1.0, 1.0) + at(u, 1.0, 1.0);
    return c / 16.0;
}

@fragment
fn fs_up(in: GlowOut) -> @location(0) vec4<f32> {
    return vec4<f32>(tent(in.uv), 1.0);
}

@fragment
fn fs_out(in: GlowOut) -> @location(0) vec4<f32> {
    // Bend towards 1, so that a strong glow keeps its colour.
    let c = vec3<f32>(1.0) - exp(-tent(in.uv) * 0.5);
#ifdef LINEAR_OUT
    return vec4<f32>(c, 0.0);
#else
    let hi = 1.055 * pow(max(c, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.4)) - 0.055;
    return vec4<f32>(select(hi, c * 12.92, c <= vec3<f32>(0.0031308)), 0.0);
#endif
}
