// Bind group 2 of the pass that veils what is far away.
@group(2) @binding(0) var air_depth: texture_depth_2d;
@group(2) @binding(1) var fog_shadows: texture_depth_2d_array;
@group(2) @binding(2) var fog_compare: sampler_comparison;
