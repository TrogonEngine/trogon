#include "pq.wgsl"

// Intersect the ray from the same-luminance grey to the colour with
// the RGB unit cube. The rational shoulder has unit slope at the knee
// and tends to the boundary without changing the chroma direction.
fn fit_gamut(c:vec3<f32>,weights:vec3<f32>)->vec3<f32>{
    let width=frame.gamut_compression;
    if width<=0.0 {return c;}
    let y=clamp(dot(c,weights),0.0,1.0);
    if y<=0.0 || y>=1.0 {return vec3<f32>(y);}
    let d=c-y;
    let upper=max(d.r,max(d.g,d.b))/(1.0-y);
    let lower=-min(d.r,min(d.g,d.b))/y;
    let radius=max(upper,lower);
    let knee=1.0-width;
    if radius<=knee || radius<0.000001 {return c;}
    let x=radius-knee;
    let reduced=knee+width*x/(width+x);
    return vec3<f32>(y)+d*(reduced/radius);
}

// Return unit-range light in the presentation target's primaries.
// A floating-point scRGB target carries negative Rec.709 channels.
fn display_rgb(c:vec3<f32>)->vec3<f32>{
    let wide=frame.working_space==1u;
    if frame.display.y<=0.0 {
        let rgb=select(c,to_rec709(c),wide);
        return clamp(fit_gamut(rgb,vec3<f32>(0.2126,0.7152,0.0722)),vec3<f32>(0.0),vec3<f32>(1.0));
    }
    if !wide && frame.display.w==0.0 && frame.gamut_compression==0.0 {return c;}
    let rgb=fit_gamut(select(to_rec2020(c),c,wide),vec3<f32>(0.2627,0.6780,0.0593));
    if frame.display.w>0.0 {return rgb;}
    return to_rec709(rgb);
}
