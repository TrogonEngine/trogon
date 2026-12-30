// The colour pictures of lights (light_image.go), in the shared lighting
// buffer: at frame.light_extra.x two rows per picture, then their texels.
fn light_image_texel(at: u32) -> vec3<f32> {
    let cell = lighting_row(at >> 2u);
    let k = at & 3u;
    let word = select(select(cell.x, cell.y, k == 1u), select(cell.z, cell.w, k == 3u), k >= 2u);
    let scale = exp2(f32(word >> 27u) - 24.0);
    return vec3<f32>(f32(word & 511u), f32((word >> 9u) & 511u), f32((word >> 18u) & 511u)) * scale;
}

// One level of the frame whose texels start at first, bilinearly.
fn light_image_level(first: u32, bits: u32, level: u32, uv: vec2<f32>, wrap: bool) -> vec3<f32> {
    let whole = 1u << bits;
    let size = whole >> level;
    // The levels before it hold (4^bits - size^2) * 4/3 texels.
    let base = first + (whole * whole - size * size) / 3u * 4u;
    let last = i32(size) - 1;
    let st = uv * f32(size) - 0.5;
    let low = floor(st);
    let part = st - low;
    let a = vec2<i32>(low);
    var x = clamp(vec2<i32>(a.x, a.x + 1), vec2<i32>(0), vec2<i32>(last));
    if (wrap) {
        x = vec2<i32>(a.x, a.x + 1) & vec2<i32>(last);
    }
    let y = clamp(vec2<i32>(a.y, a.y + 1), vec2<i32>(0), vec2<i32>(last)) * i32(size);
    // Keep the original horizontal then vertical interpolation order.
    // A single fetch site shares the inlined RGB9E5 decoder across taps.
    var taps: array<vec3<f32>,4>;
    for (var i=0u; i<4u; i++) {
        let column = select(x.x, x.y, (i & 1u) != 0u);
        let row = select(y.x, y.y, i >= 2u);
        taps[i] = light_image_texel(base + u32(row + column));
    }
    return mix(mix(taps[0],taps[1],part.x),mix(taps[2],taps[3],part.x),part.y);
}

// light_image is picture index (from one) at uv over the picture's mean,
// blurred by a Gaussian whose sigma is blur of the picture's side.
fn light_image(index: u32, uv: vec2<f32>, blur: f32, wrap: bool) -> vec3<f32> {
    let row = frame.light_extra.x + (index - 1u) * 2u;
    let head = lighting_row(row);
    let lod = clamp(log2(max(blur, 1e-6) / 0.6) + f32(head.w), 0.0, f32(head.w));
    let level = u32(lod);
    let part = lod - f32(level);
    let fade = bitcast<f32>(head.z);
    var color = vec3<f32>(0.0);
    for (var j=0u;j<select(1u,2u,fade>0.0);j++) {
        let first = select(head.x,head.y,j!=0u);
        var sample = vec3<f32>(0.0);
        for (var m=0u; m<select(1u,2u,part>0.0); m++) {
            let value = light_image_level(first,head.w,level+m,uv,wrap);
            if (m==0u) {sample=value;} else {sample=mix(sample,value,part);}
        }
        color = mix(color,sample,select(1.0,fade,j!=0u));
    }
    return color * bitcast<vec3<f32>>(lighting_row(row + 1u).xyz);
}

// projected_image is what a spot or point light sends along -dir. A spot's
// picture covers its cone, upright; a point light's is a panorama around
// its direction, whose bottom edge is where it points. width is what the
// picture is seen through: a pixel, over the distance to the light.
fn projected_coords(light: Light, dir: vec3<f32>, width: f32) -> vec3<f32> {
    let axis = light.direction_type.xyz;
    let basis = select(vec3<f32>(0.0, 1.0, 0.0), vec3<f32>(0.0, 0.0, 1.0), abs(axis.y) > 0.99);
    let right = normalize(cross(axis, basis));
    let q = vec2<f32>(dot(-dir, right), dot(dir, cross(right, axis)));
    let c = clamp(dot(-dir, axis), -1.0, 1.0);
    if (light.direction_type.w < 0.5) {
        let uv = vec2<f32>(fract(atan2(q.y, q.x + 1e-9) / 6.2831853 + 1.0), 1.0 - acos(c) / 3.14159265);
        return vec3<f32>(uv,width*0.5/3.14159265);
    }
    let co = light.cone.x;
    let scale = 0.5 * co / (max(c, 1e-3) * sqrt(max(1e-6, 1.0 - co * co)));
    return vec3<f32>(clamp(q * scale + 0.5, vec2<f32>(0.0), vec2<f32>(1.0)), width * 0.5 * scale);
}

fn projected_image(light: Light, index: u32, dir: vec3<f32>, width: f32) -> vec3<f32> {
    let st = projected_coords(light,dir,width);
    return light_image(index,st.xy,st.z,light.direction_type.w<0.5);
}
