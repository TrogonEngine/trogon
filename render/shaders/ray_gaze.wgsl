// A static threshold between radii avoids changing the sample count at a
// stationary gaze. Adjacent cells choose independently during a sweep.
fn ray_periphery(pixel:vec2<f32>)->bool{
    let g=frame.ray_gaze;
    if g.z<=0.0{return false;}
    let d=distance(pixel,g.xy);
    let cell=floor(pixel*0.5);
    let threshold=fract(52.982*fract(dot(cell,vec2<f32>(0.06711056,0.00583715))));
    return smoothstep(g.z,g.z+g.w,d)>threshold;
}
