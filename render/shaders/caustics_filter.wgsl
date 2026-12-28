// Accumulates caustics over frames. Rigid translations keep the surface
// tangent plane and the deflection relative to the incident beam.
#include "frame.wgsl"
#include "surface_buffer.wgsl"
#include "caustics_compute.wgsl"
#include "caustics_data.wgsl"

fn caustic_word(i: u32) -> u32 { return caustic_data[i]; }

fn caustic_previous(px:vec2<i32>,p:vec3<f32>)->vec4<f32> {
    let at=CAUSTIC_MOTION;
    let s=surface_unpack(textureLoad(caustic_normals,px,0));
    if !s.valid {return vec4<f32>(0.0);}
    let n=s.normal;
    var plane=p;
    var found=false;
    for(var i=0u;i<caustic_word(at+7u);i++){
        let box=at+16u+12u*i;
        if all(p>=caustic_row(box).xyz-0.002) && all(p<=caustic_row(box+4u).xyz+0.002) {
            if found {return vec4<f32>(0.0);}
            found=true;
            plane+=caustic_row(box+8u).xyz;
        }
    }
    let caster=caustic_row(at).xyz;
    let old=caustic_row(at+4u).xyz;
    let incident=caustic_row(at+8u).xyz;
    let before=caustic_row(at+12u).xyz;
    let h=dot(caster-p,n);
    let past_h=dot(old-plane,n);
    let a=-dot(n,incident);
    let b=-dot(n,before);
    if min(h,past_h)<0.001 || min(a,b)<0.1 {return vec4<f32>(0.0);}
    // The cone expands from the lamp, not the centre of the pane. Keep
    // a parallel sun beam at constant width as the receiver approaches.
    let to_light=caustic_float(at+11u);
    let was=caustic_float(at+15u);
    var magnification=1.0;
    var gain=a/b;
    if to_light>0.0 && was>0.0 {
        let distance=to_light+h/a;
        let previous=was+past_h/b;
        magnification=(previous/was)/(distance/to_light);
        gain*=previous*previous/(distance*distance);
    }
    let axis=caster+incident*(h/a);
    let old_axis=old+before*(past_h/b);
    return vec4<f32>(old_axis+(p-axis)*magnification,gain);
}

@compute @workgroup_size(8, 8)
fn cs_accumulate(@builtin(global_invocation_id) id: vec3<u32>) {
    let px = vec2<i32>(id.xy);
    let size = caustic_size();
    if (any(px >= size)) { return; }
    let at = caustic_at(px, false);
    let depth = textureLoad(caustic_scene, px, 0);
    if (depth <= 0.0) {
        caustic_data[at] = 0u;
        caustic_data[at + 1u] = 0u;
        caustic_data[at + 2u] = 0u;
        return;
    }
    let ndc = (vec2<f32>(px) + 0.5) / vec2<f32>(size) * vec2<f32>(2.0, -2.0) + vec2<f32>(-1.0, 1.0);
    let far = frame.inv_view_proj * vec4<f32>(ndc, depth, 1.0);
    let world = vec4<f32>(far.xyz / far.w, 1.0);
    let z = -(frame.view * world).z;
    var past = vec3<f32>(0.0);
    var frames = 0.0;
    var weight = 0.0;
    // 1 for moving beams, 2 for beams that something else changed.
    let motion=caustic_word(CAUSTIC_MOTION+3u);
    var old=world;
    var gain=1.0;
    if motion==1u {
        let beam=caustic_previous(px,world.xyz);
        gain=beam.w;
        old=select(vec4<f32>(0.0),vec4<f32>(beam.xyz,1.0),gain>0.5 && gain<2.0);
    }
    let clip = vec4<f32>(dot(caustic_row(16u), old), dot(caustic_row(20u), old), dot(caustic_row(24u), old), dot(caustic_row(28u), old));
    if (caustic_word(5u) != 0u && clip.w > 0.0) {
        let there = -dot(caustic_row(32u), old);
        let grid = (clip.xy / clip.w * vec2<f32>(0.5, -0.5) + 0.5) * vec2<f32>(caustic_old_size()) - 0.5;
        let f = fract(grid);
        for (var k = 0; k < 4; k++) {
            let bit = vec2<i32>(k & 1, k >> 1u);
            let q = vec2<i32>(floor(grid)) + bit;
            if (any(q < vec2<i32>(0)) || any(q >= caustic_old_size())) { continue; }
            let i = caustic_at(q, true);
            if (abs(caustic_float(i + 2u) - there) > 0.02 * there) { continue; }
            let side = select(vec2<f32>(1.0) - f, f, bit == vec2<i32>(1));
            let w = side.x * side.y;
            let b = unpack2x16float(caustic_word(i + 1u));
            past += w * vec3<f32>(unpack2x16float(caustic_word(i)), b.x);
            frames += w * b.y;
            weight += w;
        }
    }
    if (weight > 0.01) {
        past /= weight;
        frames /= weight;
    }
    frames = min(frames, caustic_float(11u) - 1.0) + 1.0;
    let now = textureLoad(caustic_splats, px, 0).rgb;
    if motion!=0u && frames>1.0 {
        // Refraction changes nonlinearly at a curved interface. Keep
        // history inside the current footprint and drop vanished beams.
        var high=now;
        var low=now;
        for(var y=-1;y<=1;y++){
            for(var x=-1;x<=1;x++){
                let q=clamp(px+vec2<i32>(x,y),vec2<i32>(0),size-1);
                let v=textureLoad(caustic_splats,q,0).rgb;
                high=max(high,v);
                low=min(low,v);
            }
        }
        past=clamp(past*gain,low,high);
    }
    let c = clamp(mix(past, now, 1.0 / frames), vec3<f32>(-60000.0), vec3<f32>(60000.0));
    caustic_data[at] = pack2x16float(c.rg);
    caustic_data[at + 1u] = pack2x16float(vec2<f32>(c.b, frames));
    caustic_data[at + 2u] = bitcast<u32>(z);
}
