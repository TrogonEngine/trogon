// Bind group 1 of the portal passes: what the opening shows.
@group(1) @binding(0) var portal_view: texture_2d<f32>;
@group(1) @binding(1) var portal_bend: texture_2d<f32>;
@group(1) @binding(2) var portal_sampler: sampler;
@group(1) @binding(3) var portal_repeat: sampler;
@group(1) @binding(4) var portal_depth: texture_depth_2d;
@group(1) @binding(5) var portal_motion: texture_2d<f32>;
@group(1) @binding(6) var portal_focus: texture_2d<f32>;
