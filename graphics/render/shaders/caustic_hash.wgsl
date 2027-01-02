// Parity separates adjacent cells, even if two spatial hashes collide.
// Each of the eight spatial neighbours has eight independent subsamples.
fn beam_bucket(cell:vec3<u32>,bins:u32)->u32 {
    let h=(cell.x*73856093u)^(cell.y*19349663u)^(cell.z*83492791u);
    let parity=(cell.x&1u)|((cell.y&1u)<<1u)|((cell.z&1u)<<2u);
    return (h%(bins/64u))*64u+parity*8u;
}
