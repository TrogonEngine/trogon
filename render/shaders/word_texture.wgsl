fn packed_word(tex: texture_2d<f32>, index: u32) -> u32 {
    let w = textureDimensions(tex).x;
    let v = vec4<u32>(textureLoad(tex,vec2<i32>(i32(index%w),i32(index/w)),0)*255.0+0.5);
    return v.x | (v.y<<8u) | (v.z<<16u) | (v.w<<24u);
}
