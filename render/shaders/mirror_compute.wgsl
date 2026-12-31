#include "frame.wgsl"

// One bit of information per tile. The screen-space map contains only
// visible water samples, after waves and the camera depth test.
@group(1) @binding(0) var mirror_uvs: texture_2d<f32>;
@group(1) @binding(1) var<storage, read_write> mirror_tiles: array<atomic<u32>>;

@compute @workgroup_size(64)
fn cs_reset(@builtin(global_invocation_id) id: vec3<u32>) {
    atomicStore(&mirror_tiles[id.x], 0u);
}

@compute @workgroup_size(8,8)
fn cs_mark(@builtin(global_invocation_id) id: vec3<u32>) {
    if (any(id.xy >= vec2<u32>(frame.viewport.xy))) { return; }
    let uv = textureLoad(mirror_uvs,vec2<i32>(id.xy),0).xy;
    if (uv.x < 0.0) { return; }
    let tile = min(vec2<u32>(uv * vec2<f32>(64.0,32.0)),vec2<u32>(63u,31u));
    let index = tile.x + 64u*tile.y;
    if (atomicLoad(&mirror_tiles[index]) == 0u) {
        atomicStore(&mirror_tiles[index],1u);
    }
}
