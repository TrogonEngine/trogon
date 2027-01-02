// Sample a repeating binary draft. At most four crossings contribute
// while the pixel is smaller than one thread. At coarser scales replace
// the draft by its exact mean warp coverage and discard unresolved slopes.
fn weave_crossing(p:vec2<f32>) -> f32 {
    let cell=vec2<u32>(p-WEAVE_SIZE*floor(p/WEAVE_SIZE));
    let bit=cell.x+u32(WEAVE_SIZE.x)*cell.y;
    let bits=select(WEAVE_BITS.x,WEAVE_BITS.y,bit>=32u);
    return f32((bits>>(bit&31u))&1u);
}

fn weave_coverage(p:vec2<f32>, footprint:vec2<f32>) -> f32 {
    let base=floor(p);
    let local=fract(p);
    let next=select(vec2<f32>(-1.0),vec2<f32>(1.0),local>=vec2<f32>(0.5));
    let f=max(vec2<f32>(0.0),0.5-min(local,1.0-local)/max(footprint,vec2<f32>(1e-5)));
    let a=mix(weave_crossing(base),weave_crossing(base+vec2<f32>(next.x,0)),f.x);
    let b=mix(weave_crossing(base+vec2<f32>(0,next.y)),weave_crossing(base+next),f.x);
    return mix(a,b,f.y);
}

// Stretch the cosine distribution of an area emitter in the thread
// frame. Reciprocal scales preserve the determinant.
var<private> thread_axis: vec3<f32>;
var<private> thread_strength: f32;
fn weave_ltc(m:mat3x3<f32>, local:mat3x3<f32>) -> mat3x3<f32> {
    let t=(local*thread_axis).xy;
    let aspect=sqrt(1.0-0.9*abs(thread_strength));
    let a=select(1.0/aspect,aspect,thread_strength>=0.0);
    let b=1.0/a;
    let xy=(a-b)*t.x*t.y;
    return mat3x3<f32>(vec3<f32>(b+(a-b)*t.x*t.x,xy,0),vec3<f32>(xy,b+(a-b)*t.y*t.y,0),vec3<f32>(0,0,1))*m;
}
