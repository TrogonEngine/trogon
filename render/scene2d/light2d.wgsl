// Light of the 2D scene. Positions are the view's pixels, y down, and z
// towards the viewer, so a 2D scene is lit as a relief seen from above.
struct Light2D {
    position: vec4<f32>, // xyz, w range
    color: vec4<f32>,    // rgb, intensity and distance scale included; w the least squared distance, below 0 for a soft light of that size
};

struct Lighting2D {
    ambient: vec4<f32>,   // rgb, w length of light tree
    sun: vec4<f32>,       // xyz towards the sun, w length of box tree
    sun_color: vec4<f32>,
    grade: vec4<f32>, // exposure, contrast, saturation; w how far the sun's edge is off its middle
    records: array<Light2D>,
};

@group(0) @binding(0) var<storage, read> lighting: Lighting2D;

// A bounding record covers all descendants. Skip a disjoint subtree
// with one jump or advance to its first child.
fn l2_step(node: Light2D, lo: vec2<f32>, hi: vec2<f32>) -> u32 {
    let outside = any(node.position.xy > hi) || any(node.color.xy < lo);
    return select(1u,u32(-node.position.w),outside);
}

// l2_reaches is whether the segment from p along d (its whole length) passes
// every box.
fn l2_reaches(p: vec3<f32>, d: vec3<f32>) -> bool {
    // The ray parameter is a fraction of d. Keep the tolerance in pixels.
    let eps = 1e-3 / max(length(d), 1e-3);
    let ray_lo = min(p.xy,p.xy+d.xy);
    let ray_hi = max(p.xy,p.xy+d.xy);
    for (var i = 0u; i < u32(lighting.sun.w); ) {
        let node = lighting.records[u32(lighting.ambient.w)+i];
        if node.position.w < 0.0 {
            i += l2_step(node,ray_lo,ray_hi);
            continue;
        }
        i++;
        var from = p;
        var along = d;
        if node.color.w != 0.0 {
            // The box is turned about its middle: turn the ray back instead.
            let middle = (node.position.xy + node.color.xy) * 0.5;
            let back = mat2x2<f32>(cos(node.color.w), -sin(node.color.w), sin(node.color.w), cos(node.color.w));
            from = vec3<f32>(middle + back * (p.xy - middle), p.z);
            along = vec3<f32>(back * d.xy, d.z);
        }
        let step = select(along, vec3<f32>(1e-4), abs(along) < vec3<f32>(1e-4));
        let a = (node.position.xyz - from) / step;
        let b = (node.color.xyz - from) / step;
        let lo = min(a, b);
        let hi = max(a, b);
        let enter = max(max(lo.x, lo.y), lo.z);
        let leave = min(min(hi.x, hi.y), hi.z);
        // Starting on a box's top is outside it.
        if (leave > max(enter, 0.0) + eps && enter < 1.0 - eps) { return false; }
    }
    for(var i=0u;i<u32(lighting.sun_color.w);){
        let record=lighting.records[u32(lighting.ambient.w)+u32(lighting.sun.w)+i];
        if record.position.w < 0.0 {
            i += l2_step(record,ray_lo,ray_hi);
            continue;
        }
        i++;
        let start=record.position;
        let edge=record.color.xy;
        let det=d.x*edge.y-d.y*edge.x;
        if abs(det)<1e-6 {continue;}
        let delta=start.xy-p.xy;
        let t=(delta.x*edge.y-delta.y*edge.x)/det;
        let u=(delta.x*d.y-delta.y*d.x)/det;
        if t>eps && t<1.0-eps && u>=0.0 && u<=1.0 && p.z+t*d.z<start.z {return false;}
    }
    return true;
}

// l2_reaches_soft is how much of a round source at the end of d, spread wide
// around it in the plane, reaches p. A narrow wall can block only the
// centre, and a narrow opening can expose only the centre.
fn l2_reaches_soft(p: vec3<f32>, d: vec3<f32>, spread: f32) -> f32 {
    let turn = 6.2831853 * fract(52.9829189 * fract(dot(floor(p.xy), vec2<f32>(0.06711056, 0.00583715))));
    var seen = 0.0;
    for (var i = 0u; i < 4u; i++) {
        let a = turn + f32(i) * 1.5707963;
        if (l2_reaches(p, d + vec3<f32>(cos(a), sin(a), 0.0) * spread * 0.95)) { seen += 1.0; }
    }
    if (seen == 0.0 || seen == 4.0) {
        // The centre only decides whether to refine. Keep the existing
        // disk weights when the edge and centre disagree.
        if (l2_reaches(p, d) == (seen == 4.0)) { return seen * 0.25; }
    }
    for (var i = 0u; i < 16u; i++) {
        let a = turn + f32(i) * 2.3999632;
        let r = sqrt((f32(i) + 0.5) / 16.0) * 0.9 * spread;
        if (l2_reaches(p, d + vec3<f32>(cos(a), sin(a), 0.0) * r)) { seen += 1.0; }
    }
    return seen / 20.0;
}

fn l2_visible(p: vec3<f32>, d: vec3<f32>, spread: f32) -> f32 {
    if (lighting.sun.w == 0.0 && lighting.sun_color.w == 0.0) { return 1.0; }
    if (spread > 0.0) { return l2_reaches_soft(p, d, spread); }
    return select(0.0, 1.0, l2_reaches(p, d));
}

// l2_grade applies the scene's grade.
fn l2_grade(c: vec3<f32>) -> vec3<f32> {
    let grade = lighting.grade;
    var rgb = c * exp2(grade.x);
    rgb = mix(vec3<f32>(dot(rgb, vec3<f32>(0.2126, 0.7152, 0.0722))), rgb, 1.0 + grade.z);
    return max(vec3<f32>(0.0), (rgb - 0.5) * (1.0 + grade.y) + 0.5);
}

// l2_lit is the light a white surface at p with normal n sends to the viewer.
// scatter is how much passes through; shine adds highlights in w.
fn l2_lit(p: vec3<f32>, n: vec3<f32>, scatter: f32, shine: f32) -> vec4<f32> {
    var sum = vec4<f32>(lighting.ambient.rgb, 0.0);
    let sun = mix(max(dot(n, lighting.sun.xyz), 0.0), 0.5, scatter);
    if (sun > 0.0 && dot(lighting.sun_color.rgb, vec3<f32>(1.0)) > 0.0) {
        let seen = l2_visible(p, lighting.sun.xyz * 10000.0, lighting.grade.w * 10000.0);
        sum = sum + vec4<f32>(lighting.sun_color.rgb * sun, l2_gloss(n, lighting.sun.xyz) * shine * sun) * seen;
    }
    for (var i = 0u; i < u32(lighting.ambient.w); ) {
        let lamp = lighting.records[i];
        let at = lamp.position;
        if at.w < 0.0 {
            i += l2_step(lamp,p.xy,p.xy);
            continue;
        }
        let shape = lighting.records[i+1u];
        i += 2u;
        let axis = shape.position.xyz;
        let kind = abs(shape.position.w);
        let casts = shape.position.w > 0.0;
        let center = at.xyz - p;
        var count = 1u;
        var right = vec3<f32>(0.0);
        var up = vec3<f32>(0.0);
        if kind >= 3.0 {
            right = shape.color.xyz;
            up = cross(axis,right)*(shape.color.w/max(length(right),1e-6));
            count = 4u;
        }
        // Equal-weight quadrature over the emitting shape. Test visibility
        // from each sample so a partial blocker produces a penumbra.
        for (var j=0u; j<count; j++) {
            var d = center;
            if kind == 5.0 {
                d += right*((f32(j)+0.5)*0.5-1.0);
            } else if count>1u {
                let radius = select(0.57735027,0.5,kind==4.0 || kind==7.0);
                d += radius*(right*select(-1.0,1.0,(j&1u)!=0u)+up*select(-1.0,1.0,(j&2u)!=0u));
            }
            let dist2 = dot(d,d);
            let f = dist2/(at.w*at.w);
            if f>=1.0 {continue;}
            let dir = d*inverseSqrt(max(dist2,1e-6));
            var facing = mix(max(dot(n,dir),0.0),0.5,scatter);
            let emission = -dot(dir,axis);
            if kind==2.0 {
                let cone = clamp((emission-shape.color.x)*shape.color.y,0.0,1.0);
                facing *= cone*cone;
            } else if kind>=3.0 && kind!=5.0 {
                facing *= select(max(emission,0.0),abs(emission),kind>=6.0);
            }
            if facing<=0.0 {continue;}
            var seen = 1.0;
            if casts {
                let spread = select(sqrt(max(-lamp.color.w,0.0)),shape.color.w,kind==5.0);
                seen = l2_visible(p,d,spread);
            }
            if seen<=0.0 {continue;}
            let window = 1.0-f*f;
            let power = seen*facing*window*window/(f32(count)*max(dist2,abs(lamp.color.w)));
            let peak = max(lamp.color.r,max(lamp.color.g,lamp.color.b));
            sum += vec4<f32>(lamp.color.rgb*power,l2_gloss(n,dir)*shine*power*peak);
        }
    }
    return sum;
}

fn l2_gloss(n: vec3<f32>, l: vec3<f32>) -> f32 {
    return pow(max(dot(n, normalize(l + vec3<f32>(0.0, 0.0, 1.0))), 0.0), 48.0) * 2.0;
}

fn l2_linear(c: vec3<f32>) -> vec3<f32> {
    let lo = c / 12.92;
    let hi = pow((c + vec3<f32>(0.055)) / 1.055, vec3<f32>(2.4));
    return select(hi, lo, c <= vec3<f32>(0.04045));
}

// l2_shown encodes linear light for the output. Up to 0.8 it is exact; above,
// it bends towards white instead of clipping.
fn l2_shown(c: vec3<f32>) -> vec3<f32> {
    let over = vec3<f32>(0.8) + 0.2 * (vec3<f32>(1.0) - exp((vec3<f32>(0.8) - c) * 5.0));
    let m = select(over, c, c <= vec3<f32>(0.8));
#ifdef LINEAR_OUT
    return m;
#else
    let hi = 1.055 * pow(max(m, vec3<f32>(0.0)), vec3<f32>(1.0 / 2.4)) - 0.055;
    return select(hi, m * 12.92, m <= vec3<f32>(0.0031308));
#endif
}
