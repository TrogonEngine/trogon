// The share of a volume's density at a point.
fn patch_density(v: FogVolume, world: vec3<f32>, cell: f32) -> f32 {
    let u = (v.inverse * vec4<f32>(world, 1.0)).xyz;
    // Metres inside the surface.
    let out = 0.5 - abs(u);
    let round = min(v.size.x, v.size.z);
    var inside: f32;
    if (v.size.w < 0.5) {
        let m = out * v.size.xyz;
        inside = min(m.x, min(m.y, m.z));
    } else if (v.size.w < 1.5) {
        inside = (0.5 - length(u)) * min(round, v.size.y);
    } else {
        inside = min(out.y * v.size.y, (0.5 - length(u.xz)) * round);
    }
    if (inside <= 0.0) { return 0.0; }
    var density = smoothstep(0.0, max(v.look.x, 1e-3), inside) * exp(-v.look.y * (u.y + 0.5) * v.size.y);
    if (v.look.z > 0.0) {
        // Clouds smaller than a cell would only flicker.
        let shown = v.look.z * (1.0 - smoothstep(0.25, 0.75, cell * v.look.w));
        let p = (world - v.offset.xyz) * v.look.w;
        var n=0.0;
        for(var j=0u;j<3u;j++){
            let at=select(select(p,p*2.03+7.1,j==1u),p*4.1+3.7,j==2u);
            n+=select(select(0.58,0.28,j==1u),0.14,j==2u)*fog_noise3(at);
        }
        density *= mix(1.0, 2.0 * smoothstep(0.32, 0.68, n), shown);
    }
    return density;
}
