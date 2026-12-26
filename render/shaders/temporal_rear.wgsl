// Third pair of temporal inputs, using the layer layout.
@group(3) @binding(1) var far_front: texture_2d<f32>;
@group(3) @binding(3) var far_front_weights: texture_2d<f32>;
@group(3) @binding(7) var far_back: texture_2d<f32>;
@group(3) @binding(8) var far_back_weights: texture_2d<f32>;
