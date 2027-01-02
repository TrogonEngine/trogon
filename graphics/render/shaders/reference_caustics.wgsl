// Photon grid packed by reference_caustics.go, after the strip and any
// area-light table. Word offsets in the grid are relative to its base.
fn ref_flux(at: u32) -> vec3<f32> {
    return vec3<f32>(bitcast<f32>(rt_out[at]), bitcast<f32>(rt_out[at+1u]), bitcast<f32>(rt_out[at+2u]));
}

struct RefGather {
    flux: vec3<f32>,
    variance: vec3<f32>,
}

fn ref_gather(grid: u32, inst: u32, pos: vec3<f32>, n: vec3<f32>, band: u32, bands: u32, measure: bool) -> RefGather {
    let format = bitcast<f32>(rt_out[grid+1u]);
    let scale = abs(format); // 1 / (2 * radius)
    let stride = select(8u,10u,format<0.0);
    let mask = rt_out[grid+2u];
    let offsets = grid + rt_out[grid+3u];
    let lo = vec3<i32>(floor(pos * scale - vec3<f32>(0.5)));
    var sum = vec3<f32>(0.0);
    var squares = vec3<f32>(0.0);
    // The eight corners exhaust a gather disc's bounding box. The low
    // bits distinguish neighbours and wavelengths even on a hash collision.
    for (var corner = 0u; corner < 8u; corner++) {
        let step = vec3<u32>(corner, corner >> 1u, corner >> 2u) & vec3<u32>(1u);
        let cell = bitcast<vec3<u32>>(lo) + step;
        let hash = (cell.x * 73856093u) ^ (cell.y * 19349663u) ^ (cell.z * 83492791u);
        let parity = (cell.x & 1u) | ((cell.y & 1u) << 1u) | ((cell.z & 1u) << 2u);
        let key = ((hash * bands + band) * 8u + parity) & mask;
        let end = grid + rt_out[offsets+key+1u];
        for (var at = grid + rt_out[offsets+key]; at < end; at += stride) {
            if (rt_out[at+7u] != inst+1u) { continue; }
            let delta = (pos - ref_flux(at)) * (2.0 * scale);
            let d2 = dot(delta, delta);
            if (d2 >= 1.0 || abs(dot(n, delta)) > 0.15) { continue; }
            let normal = normalize(corner_normal(bitcast<f32>(rt_out[at+6u])));
            if (dot(n, normal) > 0.85) {
                var kernel=1.0-d2;
                if format<0.0 {
                    let axis=unpack2x16float(rt_out[at+8u]);
                    let extent=unpack2x16float(rt_out[at+9u]);
                    let across=dot(delta,vec3<f32>(axis,extent.x));
                    // The major radius is unchanged. Scale up density by
                    // the reciprocal area of the contracted ellipse.
                    kernel=max(0.0,kernel-across*across)*extent.y;
                }
                let light = kernel * ref_flux(at+3u);
                sum += light;
                // Approximate shot noise by treating local photon arrivals
                // as independent. Use the same kernel as the flux estimate.
                if measure { squares += light * light; }
            }
        }
    }
    // The integral of 1 - d²/r² over the disc is pi*r²/2. Each spectral
    // path sees one sixteenth of the emitted photons, in its own band.
    let weight = 8.0 * scale * scale * f32(bands) / 3.14159265;
    return RefGather(sum * weight, squares * (weight * weight));
}
