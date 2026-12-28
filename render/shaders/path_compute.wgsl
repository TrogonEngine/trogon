// Bind group 1 of the filter stages of traced lighting.
@group(1) @binding(0) var<storage, read_write> path_data: array<u32>;
// The trained network's weights, or one unused vector.
@group(1) @binding(1) var<storage, read> path_weights: array<vec4<f32>>;
// What the network chose for each pixel (path_neural.wgsl), or unused.
@group(1) @binding(2) var<storage, read_write> path_net: array<u32>;
@group(1) @binding(3) var<storage, read_write> path_net_tail: array<u32>;
@group(1) @binding(4) var path_velocity: texture_2d<f32>;
#include "path_pages_compute.wgsl"

fn path_word(i:u32) -> u32 {
    let span = arrayLength(&path_data);
    if i < span { return path_data[i]; }
    return path_page_read(i,span);
}

fn path_put(i:u32, value:u32) {
    let span = arrayLength(&path_data);
    if i < span { path_data[i]=value; }
    else { path_page_write(i,span,value); }
}
