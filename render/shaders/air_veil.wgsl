// How much of what lies distance metres away along dir the physical sky's
// air hides. Its density falls off with height.
#include "aerosol.wgsl"
fn air_cover(dir: vec3<f32>, distance: f32) -> vec3<f32> {
    let k = frame.air_veil.w * dir.y * distance;
    var path = distance;
    if (abs(k) > 1e-4) {
        path *= (1.0 - exp(-clamp(k, -20.0, 20.0))) / k;
    }
    var dust = 0.0;
    for (var i=0u; i<u32(frame.aerosol_loss.w); i++) {
        dust += aerosol_column(frame.aerosol_field[i*2u],frame.aerosol_field[i*2u+1u].xyz,vec3<f32>(0.0),dir,distance);
    }
    return vec3<f32>(1.0) - exp(-frame.air_veil.rgb * path - frame.aerosol_loss.rgb * dust);
}
