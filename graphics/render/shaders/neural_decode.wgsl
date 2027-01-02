#include "fullscreen.wgsl"
@group(0) @binding(0) var<storage,read> encoded: array<u32>;
fn model_word(i:u32)->u32{return encoded[i];}
#include "neural_model.wgsl"

struct DecodeVertex {
    @builtin(position) pos: vec4<f32>,
    @location(0) @interpolate(flat) offset: u32,
    @location(1) @interpolate(flat) columns: u32,
};

@vertex
fn vs_decode(@builtin(vertex_index) i:u32,@builtin(instance_index) level:u32) -> DecodeVertex {
    let info=neural_level(0u,level);
    return DecodeVertex(fullscreen(i,0.0),info.x,info.y);
}

@fragment
fn fs_decode(in:DecodeVertex) -> @location(0) vec4<f32> {
    return neural_texel(0u,in.offset,in.columns,vec2<u32>(in.pos.xy));
}
