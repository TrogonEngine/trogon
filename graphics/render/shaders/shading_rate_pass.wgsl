// Bind group 1 of the pass that chooses the shading rates.
struct ShadingRates {
    gaze:vec4<f32>, // centre in scene pixels, radius, transition width
    prior:vec4<f32>, // previous centre for one-frame sweep
    to_last: mat4x4<f32>, // clip space of this frame to that of the last one
    info: vec4<f32>,      // threshold, measured exposure flag, gain, object mask offset or zero
    tile: vec4<u32>,      // width and height of a tile in pixels, which tiles look again, 1 in odd frames
};

@group(1) @binding(0) var rate_depth: texture_depth_2d;
@group(1) @binding(1) var rate_scene: texture_2d<f32>; // the last frame
@group(1) @binding(2) var rate_exposure: texture_2d<f32>; // one texel, in EV
@group(1) @binding(3) var<uniform> rates: ShadingRates;
// The rates of this frame and the last one, which change places. A shader
// cannot read the texture they go to on every device.
@group(1) @binding(4) var<storage, read_write> rate_kept: array<u32>;
