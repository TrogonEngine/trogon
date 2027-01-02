// Fills the fog grid with the volumes' scattering and extinction
// (god3.fog_volume). An instance is one volume in one slice of the grid, and
// the blending adds up what overlaps.
#include "frame.wgsl"
#include "fog_volume_pass.wgsl"
#include "fog_grid.wgsl"
#include "weather_noise.wgsl"

struct CellOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) @interpolate(flat) volume: u32,
    @location(1) @interpolate(flat) slice: f32,
};

@vertex
fn vs_main(@builtin(vertex_index) i: u32, @location(0) bounds: vec4<f32>, @location(1) which: vec4<f32>) -> CellOut {
    // bounds are the cells it covers.
    var corners = array<vec2<f32>, 6>(vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 0.0), vec2<f32>(0.0, 1.0),
                                      vec2<f32>(0.0, 1.0), vec2<f32>(1.0, 0.0), vec2<f32>(1.0, 1.0));
    let at = fog_tile(which.y) + mix(bounds.xy, bounds.zw, corners[i]);
    var out: CellOut;
    out.pos = vec4<f32>(at.x / FOG_ATLAS.x * 2.0 - 1.0, 1.0 - at.y / FOG_ATLAS.y * 2.0, 0.0, 1.0);
    out.volume = u32(which.x);
    out.slice = which.y;
    return out;
}

#include "fog_patch.wgsl"

@fragment
fn fs_main(in: CellOut) -> @location(0) vec4<f32> {
    let v = patches.volumes[in.volume];
    let cell = floor(in.pos.xy) - fog_tile(in.slice);
    // A far slice is much deeper than its cells are wide, so take some
    // samples through it.
    let width = 2.0 * fog_edge(in.slice + 1.0) * abs(frame.inv_proj[1][1]) / FOG_CELLS.y;
    var density = 0.0;
    for (var i = 0.0; i < 4.0; i += 1.0) {
        let shift = vec3<f32>(frame.fog_shift.xy, (i + frame.fog_shift.z) * 0.25);
        density += 0.25 * patch_density(v, fog_cell_world(cell, in.slice, shift), width);
    }
    if (density <= 0.0) { discard; }
    return v.fog * density;
}

fn fog_cell_world(cell: vec2<f32>, slice: f32, shift: vec3<f32>) -> vec3<f32> {
    let uv = (cell + shift.xy) / FOG_CELLS;
    let near = frame.inv_proj * vec4<f32>(uv.x * 2.0 - 1.0, 1.0 - uv.y * 2.0, 1.0, 1.0);
    let dir = normalize((vec4<f32>(near.xyz / near.w, 0.0) * frame.view).xyz);
    return frame.camera_pos.xyz + dir * fog_edge(slice + shift.z);
}
