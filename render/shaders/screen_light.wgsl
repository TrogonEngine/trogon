#include "srgb.wgsl"
#include "pq.wgsl"

// What is drawn over a finished HDR frame is put together in sRGB values, so
// that it blends as in SDR. 1 is the UI luminance of the display, and what is
// brighter in the frame goes above it. These go from the output's values,
// linear or PQ, to those and back.
//
// Colours outside Rec.709 have values below 0. Mirror the curve for them.
fn screen_from_output(c: vec3<f32>) -> vec3<f32> {
    var light = c;
    if (frame.display.w > 0.0) { light = from_hdr10_pq(c); }
    light /= frame.display.z;
    return sign(light) * srgb(abs(light));
}

fn output_from_screen(c: vec3<f32>) -> vec3<f32> {
    let light = sign(c) * from_srgb(abs(c)) * frame.display.z;
    if (frame.display.w > 0.0) { return hdr10_pq(light); }
    return light;
}
