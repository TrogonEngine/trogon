#include "word_texture.wgsl"

fn ply(i:u32)->u32 { return packed_word(look_texture,i); }
#include "ply_ranges.wgsl"
