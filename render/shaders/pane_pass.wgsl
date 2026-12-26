// Per-instance HDR and reverse depth, plus the opaque prepass.
@group(1) @binding(0) var pane_colors: texture_2d_array<f32>;
@group(1) @binding(1) var pane_depths: texture_depth_2d_array;
@group(1) @binding(2) var pane_solid: texture_depth_2d;
