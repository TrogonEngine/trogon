#include "types.wgsl"
struct EmitterData {
    source: vec4<f32>,       // position, age in seconds
    spread: vec4<f32>,       // half extents, lifetime
    velocity: vec4<f32>,     // velocity, restitution
    jitter: vec4<f32>,       // velocity jitter, trail time
    gravity: vec4<f32>,      // acceleration, field size
    size: vec4<f32>,
    tint: vec4<f32>,
    look: vec4<f32>,
    control: vec4<u32>,      // seed, count, flags, index count
    shading: vec4<u32>,      // particle shading, look slot, first index, reserved
    budget: vec4<f32>,       // distance, significance, first slot
    slabs: vec4<f32>,        // near depth, step, first slice command, slab count
    field: array<vec4<f32>, 8>,
    flow_box: vec4<f32>,
    flow: vec4<f32>, // dimension, coupling, displacement scale, packed pool offset
    solids: array<vec4<f32>,16>,
    basis: array<vec4<f32>,3>, // initial linear transform and world angular velocity
    parts: array<vec4<u32>,7>, // count, first index, command base, reserved
    events: vec4<u32>, // first child block, slot cap, primary count, child
    merge: vec4<u32>, // enabled, block count, leader, tie-breaking seed
};
@group(0) @binding(0) var<uniform> fx_frame: Frame;
@group(0) @binding(1) var fx_depth: texture_depth_2d;
@group(0) @binding(2) var<storage,read> fx_sources: array<EmitterData>;
@group(0) @binding(3) var<storage,read_write> fx_vertices: array<u32>;
@group(0) @binding(4) var<storage,read_write> fx_args: array<u32>;
@group(0) @binding(5) var<storage,read> fx_flow: array<vec4<f32>>;
@group(0) @binding(6) var<storage,read> fx_pool: array<u32>;

// Each workgroup simulates a block of one emitter. Reconstruct paths from the
// event clock, so scrubbing needs neither checkpoints nor host particles.
var<workgroup> fx_keys: array<vec2<f32>,256>;
var<workgroup> fx_position: array<vec4<f32>,256>;
var<workgroup> fx_axis: array<vec4<f32>,256>;
var<workgroup> fx_curve: array<vec2<f32>,17>;
var<workgroup> fx_uv: array<f32,256>;
var<workgroup> fx_pixels: atomic<u32>;
var<workgroup> fx_contacts: atomic<u32>;

fn fx_rand(n:u32) -> f32 {
    var h = n ^ (n >> 16u);
    h *= 0x7feb352du;
    h ^= h >> 15u;
    h *= 0x846ca68bu;
    return f32((h ^ (h >> 16u)) >> 8u) / 8388608.0 - 1.0;
}
fn fx_random(n:u32) -> vec3<f32> {
    return vec3<f32>(fx_rand(n),fx_rand(n+1u),fx_rand(n+2u));
}
fn fx_field(i:u32, uvw:vec3<f32>) -> vec3<f32> {
    let t=clamp(uvw,vec3<f32>(0.0),vec3<f32>(1.0));
    let a=mix(fx_sources[i].field[0],fx_sources[i].field[1],t.x);
    let b=mix(fx_sources[i].field[2],fx_sources[i].field[3],t.x);
    let c=mix(fx_sources[i].field[4],fx_sources[i].field[5],t.x);
    let d=mix(fx_sources[i].field[6],fx_sources[i].field[7],t.x);
    return mix(mix(a,b,t.y),mix(c,d,t.y),t.z).xyz;
}

// Trilinear velocity from the current pressure-projected smoke grid.
// Fade across the outer voxel so particles cross the edge continuously.
fn fx_velocity(i:u32,pos:vec3<f32>)->vec3<f32>{
    let box=fx_sources[i].flow_box;
    let flow=fx_sources[i].flow;
    let n=u32(flow.x);
    let cell=(pos-box.xyz)*((flow.x-1.0)/box.w);
    let edge=min(cell,vec3<f32>(flow.x-1.0)-cell);
    let border=min(edge.x,min(edge.y,edge.z));
    if border<=0.0 {return vec3<f32>(0.0);}
    let lo=vec3<u32>(cell);
    let f=fract(cell);
    var sum=vec3<f32>(0.0);
    for(var j=0u;j<8u;j++){
        let delta=vec3<u32>(j&1u,(j>>1u)&1u,(j>>2u)&1u);
        let q=lo+delta;
        let k=q.x+n*(q.y+n*q.z);
        let w=select(vec3<f32>(1.0)-f,f,delta!=vec3<u32>(0u));
        var v=vec3<f32>(0.0);
        if flow.z>0.0 {
            let at=bitcast<u32>(flow.w)+2u*k;
            v=vec3<f32>(unpack2x16float(fx_pool[at]),unpack2x16float(fx_pool[at+1u]).x)*flow.z;
        } else {
            v=fx_flow[2u*k].xyz;
        }
        sum+=v*(w.x*w.y*w.z);
    }
    return sum*(flow.y*smoothstep(0.0,1.0,border));
}

fn fx_path(i:u32, start:vec3<f32>, velocity:vec3<f32>, t:f32) -> vec3<f32>{
    let g=fx_sources[i].gravity;
    var accel=g.xyz;
    if (g.w>0.0) {
        let mid=start + velocity*(0.5*t) + g.xyz*(0.125*t*t);
        accel+=fx_field(i,(mid-fx_sources[i].source.xyz)/g.w + vec3<f32>(0.5));
    }
    var drift=vec3<f32>(0.0);
    if fx_sources[i].flow.y>0.0 && fx_sources[i].flow_box.w>0.0 {
        let step=t*0.25;
        for (var j=0u; j<4u; j++){
            let at=(f32(j)+0.5)*step;
            let mid=start+velocity*at+accel*(0.5*at*at)+drift;
            drift+=fx_velocity(i,mid)*step;
        }
    }
    return start + velocity*t + accel*(0.5*t*t)+drift;
}
struct FxPath {
    position: vec3<f32>, time:f32,
    point: vec3<f32>, normal:vec3<f32>,
};

// Sweep each chord against the actual solid rather than checking just
// its endpoint. A thin box can catch a particle even at high speed.
fn fx_intersect(p:vec3<f32>, delta:vec3<f32>, halfSize:vec3<f32>, radius:f32)->vec4<f32>{
    let miss=vec4<f32>(0.0,0.0,0.0,2.0);
    if radius>0.0 {
        let a=dot(delta,delta);
        let b=dot(p,delta);
        let q=dot(p,p)-radius*radius;
        let disc=b*b-a*q;
        if a<1e-15 || disc<0.0 || q<0.0 || b>=0.0 {return miss;}
        let t=(-b-sqrt(disc))/a;
        return vec4<f32>(normalize(p+delta*t),t);
    }
    let parallel=abs(delta)<vec3<f32>(1e-9);
    if any(parallel & (abs(p)>halfSize)) {return miss;}
    let inv=1.0/select(delta,vec3<f32>(1.0),parallel);
    let a=(-halfSize-p)*inv;
    let b=( halfSize-p)*inv;
    let lo=select(min(a,b),vec3<f32>(-1.0),parallel);
    let hi=select(max(a,b),vec3<f32>(2.0),parallel);
    let near=max(lo.x,max(lo.y,lo.z));
    if near<0.0 || near>min(hi.x,min(hi.y,hi.z)) {return miss;}
    var axis=vec3<f32>(0.0,0.0,1.0);
    if near==lo.y {axis=vec3<f32>(0.0,1.0,0.0);}
    if near==lo.x {axis=vec3<f32>(1.0,0.0,0.0);}
    return vec4<f32>(-axis*sign(delta),near);
}

fn fx_world(i:u32,start:vec3<f32>,velocity:vec3<f32>,t:f32)->FxPath{
    var result=FxPath(fx_path(i,start,velocity,t),-1.0,vec3<f32>(0.0),vec3<f32>(0.0));
    let count=u32(fx_sources[i].budget.w);
    if count==0u {return result;}
    let dt=fx_sources[i].spread.w/16.0;
    var origin=start;
    for(var j=0u;j<16u;j++){
        let segmentStart=f32(j)*dt;
        if segmentStart>=t {break;}
        let end=fx_path(i,start,velocity,segmentStart+dt);
        let line=end-origin;
        var closest=vec4<f32>(0.0,0.0,0.0,2.0);
        for(var k=0u;k<count;k++){
            let shape=fx_sources[i].solids[2u*k];
            let hit=fx_intersect(origin-shape.xyz,line,fx_sources[i].solids[2u*k+1u].xyz,shape.w);
            if hit.w>=0.0 && hit.w<closest.w {closest=hit;}
        }
        let when=segmentStart+dt*closest.w;
        if closest.w<=1.0 && when<=t {
            result.time=when;
            result.point=origin+line*closest.w;
            result.normal=closest.xyz;
            let penetration=max(0.0,dot(result.point-result.position,result.normal));
            result.position+=result.normal*(0.005+(1.0+fx_sources[i].velocity.w)*penetration);
            break;
        }
        origin=end;
    }
    return result;
}

fn fx_screen(p:vec3<f32>)->vec2<f32>{
    let clip=fx_frame.view_proj*vec4<f32>(p,1.0);
    return clip.xy/max(clip.w,0.001)*(0.5*fx_frame.viewport.xy);
}

// Curvature density follows the square root of chord error. The second
// integral is world arc length, independent of the number of segments.
fn fx_curve_table(i:u32,start:vec3<f32>,v:vec3<f32>,life:f32,pixels:f32){
    var a=start;
    var total=vec2<f32>(0.0);
    fx_curve[0]=total;
    for(var j=0u;j<16u;j++){
        let m=fx_world(i,start,v,(f32(j)+0.5)*(life/16.0)).position;
        let b=fx_world(i,start,v,f32(j+1u)*(life/16.0)).position;
        let x=fx_screen(a);
        let line=fx_screen(b)-x;
        let delta=fx_screen(m)-x;
        let at=clamp(dot(line,delta)/max(dot(line,line),1e-12),0.0,1.0);
        let error=length(delta-at*line);
        total+=vec2<f32>(max(0.01,sqrt(error/max(0.001,pixels))),distance(a,m)+distance(m,b));
        fx_curve[j+1u]=total;
        a=b;
    }
}

// Map cumulative error to an age and a normalised texture distance.
fn fx_curve_point(fraction:f32)->vec2<f32>{
    let total=fx_curve[16];
    let goal=fraction*total.x;
    for(var j=0u;j<16u;j++){
        let hi=fx_curve[j+1u];
        if goal<=hi.x{
            let lo=fx_curve[j];
            let t=(goal-lo.x)/max(hi.x-lo.x,1e-9);
            return vec2<f32>((f32(j)+t)/16.0,mix(lo.y,hi.y,t)/max(total.y,1e-9));
        }
    }
    return vec2<f32>(1.0);
}
// Further submeshes reference the same sorted instance stream. Only
// their index range and the material bound by the draw pass change.
fn fx_parts(i:u32,cut:u32,visible:u32,first:u32){
    if fx_sources[i].control.w==0u {return;}
    for(var j=0u;j<7u;j++){
        let part=fx_sources[i].parts[j];
        if part.x==0u {break;}
        let a=(part.z+cut)*8u;
        fx_args[a]=part.x;
        fx_args[a+1u]=visible;
        fx_args[a+2u]=part.y;
        fx_args[a+3u]=0u;
        fx_args[a+4u]=first;
    }
}
fn fx_write(at:u32,x:f32){fx_vertices[at]=bitcast<u32>(x);}
fn fx_vec(at:u32,x:vec3<f32>){
    fx_write(at,x.x);fx_write(at+1u,x.y);fx_write(at+2u,x.z);
}

@compute @workgroup_size(256)
fn cs_effects(@builtin(local_invocation_index) lane:u32,@builtin(workgroup_id) group:vec3<u32>){
    fx_simulate(group.x,lane);
}

@compute @workgroup_size(256)
fn cs_impact(@builtin(local_invocation_index) lane:u32,@builtin(workgroup_id) group:vec3<u32>){
    fx_simulate(group.x+fx_sources[0].events.z,lane);
}

fn fx_simulate(i:u32,lane:u32){
    let control=fx_sources[i].control;
    let source=fx_sources[i].source;
    let budget=fx_sources[i].budget;
    let life=fx_sources[i].spread.w;
    let flags=control.z;
    let ribbon=(flags&4u)!=0u;
    let burst=(flags&1u)!=0u;
    let firstSlot=u32(budget.z);
    let id=firstSlot+lane;
    let seed=control.x+select(id*7u,0u,ribbon);
    var initial=source.xyz + fx_sources[i].spread.xyz*fx_random(seed+1u);
    var velocity=fx_sources[i].velocity.xyz + fx_sources[i].jitter.xyz*fx_random(seed+4u);
    var ratio=budget.y;
    if (budget.x>0.0) {
        ratio*=clamp(2.0-2.0*distance(source.xyz,fx_frame.camera_pos.xyz)/budget.x,0.0,1.0);
    }
    var total=u32(ceil(ratio*f32(control.y)));
    let tolerance=bitcast<f32>(fx_sources[i].shading.w);
    let adaptive=ribbon && tolerance>0.0;
    if adaptive && lane==0u {fx_curve_table(i,initial,velocity,life,tolerance);}
    workgroupBarrier();
    if adaptive {total=min(total,max(1u,u32(ceil(fx_curve[16].x))));}
    let count=min(256u,total-min(firstSlot,total));
    let dt=life/f32(max(total,1u));
    var age=source.w;
    if (!burst) { age=fract(source.w/life + 0.5*fx_rand(seed)+0.5)*life; }
    var trail=select(fx_sources[i].jitter.w,dt,ribbon);
    fx_uv[lane]=0.0;
    if (ribbon) { age=dt*f32(id+1u); }
    if adaptive && lane<count {
        let a=fx_curve_point(f32(id)/f32(total));
        let b=fx_curve_point(f32(id+1u)/f32(total));
        age=life*b.x;
        trail=life*(b.x-a.x);
        // Ribbons take their rotation from the tangent. A negative
        // marker and two 12-bit endpoints fit exactly in the spin word.
        fx_uv[lane]=-64.0-round(a.y*4094.0)*4095.0-round(b.y*4094.0);
    }
    let events=fx_sources[i].events;
    let event=(events.x*256u+id)*25u;
    if id<events.y {fx_write(event+3u,-1.0);}
    if events.w!=0u {
        let data=(i*256u+lane)*25u;
        initial=bitcast<vec3<f32>>(vec3<u32>(fx_vertices[data],fx_vertices[data+1u],fx_vertices[data+2u]));
        age=bitcast<f32>(fx_vertices[data+3u]);
        let normal=bitcast<vec3<f32>>(vec3<u32>(fx_vertices[data+4u],fx_vertices[data+5u],fx_vertices[data+6u]));
        velocity+=normal*fx_sources[i].velocity.w;
    }
    // Each child reads its event before the same block becomes sorted
    // vertex storage. No host readback or persistent event list.
    storageBarrier();
    if (lane==0u){atomicStore(&fx_pixels,0u);atomicStore(&fx_contacts,0u);}
    workgroupBarrier();
    var key=vec2<f32>(1e30,f32(lane));
    if (lane<count && age>=0.0 && (events.w!=0u || source.w>=0.0) && (!burst || select(source.w,age,events.w!=0u)<life)){
        let motion=fx_world(i,initial,velocity,age);
        var pos=motion.position;
        if motion.time>=0.0 {
            atomicAdd(&fx_contacts,1u);
            if id<events.y {
                fx_vec(event,motion.point+motion.normal*0.005);
                fx_write(event+3u,age-motion.time);
                fx_vec(event+4u,motion.normal);
            }
        }
        var axis=vec3<f32>(0.0);
        if (trail>0.0){
            axis=pos-fx_world(i,initial,velocity,max(0.0,age-trail)).position;
            pos-=axis*0.5;
        }
        var clip=fx_frame.view_proj*vec4<f32>(pos,1.0);
        if ((flags&2u)!=0u && clip.w>0.0 && all(abs(clip.xy)<vec2<f32>(clip.w))) {
            let xy=clip.xy/clip.w;
            let pixel=vec2<i32>((xy*vec2<f32>(0.5,-0.5)+vec2<f32>(0.5))*fx_frame.viewport.xy);
            let depth=textureLoad(fx_depth,pixel,0);
            let old=fx_frame.view_proj*vec4<f32>(initial,1.0);
            if(depth>clip.z/clip.w && old.w>0.0 && old.z/old.w>=depth){
                let hit=fx_frame.inv_view_proj*vec4<f32>(xy,depth,1.0);
                let plane=hit.xyz/hit.w;
                let normal=normalize(fx_frame.camera_pos.xyz-plane);
                pos+=normal*(0.005+max(0.0,dot(plane-pos,normal))*(1.0+fx_sources[i].velocity.w));
                clip=fx_frame.view_proj*vec4<f32>(pos,1.0);
                atomicAdd(&fx_contacts,1u);
            }
        }
        var size=mix(fx_sources[i].size.xy,fx_sources[i].size.zw,age/life);
        if (trail>0.0){size.y=0.5*length(axis);}
        let extent=length(size)*abs(vec2<f32>(fx_frame.proj[0].x,fx_frame.proj[1].y));
        if (clip.w>0.0 && clip.z>=0.0 && clip.z<=clip.w && all(abs(clip.xy)<=vec2<f32>(clip.w)+extent)){
            key.x=(fx_frame.view*vec4<f32>(pos,1.0)).z;
            fx_position[lane]=vec4<f32>(pos,age);
            fx_axis[lane]=vec4<f32>(axis,fx_rand(seed)*0.5+0.5);
            let pixel_size=min(fx_frame.viewport.xy,size*abs(vec2<f32>(fx_frame.proj[0].x,fx_frame.proj[1].y))*fx_frame.viewport.xy/clip.w);
            atomicAdd(&fx_pixels,u32(min(pixel_size.x*pixel_size.y,16777215.0)));
        }
    }
    fx_keys[lane]=key;
    workgroupBarrier();
    // Each compare-exchange has one writer for both elements.
    for(var width=2u;width<=256u;width*=2u){
        for(var stride=width/2u;stride>0u;stride/=2u){
            let other=lane^stride;
            if(lane<other){
                let a=fx_keys[lane];let b=fx_keys[other];
                let less=b.x<a.x || (b.x==a.x && b.y<a.y);
                if(less==((lane&width)==0u)){fx_keys[lane]=b;fx_keys[other]=a;}
            }
            workgroupBarrier();
        }
    }
    let sorted=fx_keys[lane];
    let args=i*8u;
    if(lane==0u){
        var visible=0u;
        for(var j=0u;j<256u;j++){if(fx_keys[j].x>=1e30){break;} visible++;}
        fx_args[args]=select(6u,control.w,control.w!=0u);
        fx_args[args+1u]=visible;
        fx_args[args+2u]=fx_sources[i].shading.z;
        fx_args[args+3u]=0u;
        fx_args[args+4u]=0u;
        fx_args[args+5u]=atomicLoad(&fx_pixels);
        fx_args[args+6u]=atomicLoad(&fx_contacts);
        fx_args[args+7u]=count;
        fx_parts(i,0u,visible,0u);
        // Partition the already sorted stream. Each particle belongs to
        // exactly one cut, including particles beyond the volume bounds.
        // Leave the original command intact for heat and statistics.
        let slabs=fx_sources[i].slabs;
        if slabs.y>0.0 {
            var end=visible;
            for(var j=0u; j<=u32(slabs.w); j++) {
                let depth=slabs.x+(f32(j)+0.5)*slabs.y;
                var first=end;
                while first>0u {
                    if j<u32(slabs.w) && -fx_keys[first-1u].x>depth {break;}
                    first--;
                }
                let a=(u32(slabs.z)+j)*8u;
                fx_args[a]=select(6u,control.w,control.w!=0u);
                fx_args[a+1u]=end-first;
                fx_args[a+2u]=fx_sources[i].shading.z;
                fx_args[a+3u]=select(first,0u,control.w!=0u);
                fx_args[a+4u]=select(0u,first,control.w!=0u);
                fx_parts(i,j+1u,end-first,first);
                end=first;
            }
        }
    }
    if(sorted.x>=1e30){return;}
    let index=u32(sorted.y);
    let point=fx_position[index];
    let tangent=fx_axis[index];
    let u=point.w/life;
    let at=(i*256u+lane)*25u;
    var tint=fx_sources[i].tint;
    let size=mix(fx_sources[i].size.xy,fx_sources[i].size.zw,u);
    var opacity=tint.w*(1.0-u);
    if (ribbon){opacity=tint.w;}
    // A premultiplied colour fades with its alpha.
    else if (fx_sources[i].shading.x&0x40000000u)!=0u {tint=vec4<f32>(tint.xyz*(1.0-u),tint.w);}
    if (control.w!=0u){
        for(var j=0u;j<25u;j++){fx_vertices[at+j]=0u;}
        if (flags&8u)!=0u {opacity=tint.w;}
        let omega=vec3<f32>(fx_sources[i].basis[0].w,fx_sources[i].basis[1].w,fx_sources[i].basis[2].w);
        let angle=length(omega)*point.w;
        let axis=omega/max(length(omega),1e-9);
        for(var k=0u;k<3u;k++){
            let v=fx_sources[i].basis[k].xyz*select(size.x,size.y,k==1u);
            let turned=v*cos(angle)+cross(axis,v)*sin(angle)+axis*(dot(axis,v)*(1.0-cos(angle)));
            fx_vec(at+4u*k,turned);
        }
        fx_vec(at+12u,point.xyz);fx_write(at+15u,1.0);
        fx_vec(at+16u,tint.xyz);fx_write(at+19u,opacity);
    }else{
        fx_vec(at,point.xyz);
        fx_write(at+3u,size.x);
        let length_axis=length(tangent.xyz);
        fx_write(at+4u,select(size.y,length_axis*0.5,length_axis>1e-6));
        fx_vec(at+5u,tint.xyz);fx_write(at+8u,opacity);
        fx_vec(at+9u,vec3<f32>(0.0));fx_vec(at+12u,tangent.xyz/max(length_axis,1e-6));
        let params=fx_sources[i].look;
        fx_vec(at+15u,params.xyz);fx_write(at+18u,params.w);
        fx_write(at+19u,u);fx_write(at+20u,point.w);fx_write(at+21u,tangent.w);
        fx_write(at+22u,fx_uv[index]);
        fx_vertices[at+23u]=fx_sources[i].shading.x;
        fx_vertices[at+24u]=fx_sources[i].shading.y;
    }
}

// Merge the sorted blocks directly into the second half of the instance
// buffer. Each lane finds its unique global rank by binary search. Keep
// the original commands for heat distortion and per-emitter diagnostics.
fn fx_depth_key(slot: u32) -> f32 {
    let a=slot*25u;
    let p=bitcast<vec3<f32>>(vec3<u32>(fx_vertices[a],fx_vertices[a+1u],fx_vertices[a+2u]));
    return (fx_frame.view*vec4<f32>(p,1.0)).z;
}

@compute @workgroup_size(256)
fn cs_merge(@builtin(local_invocation_index) lane:u32,@builtin(workgroup_id) group:vec3<u32>){
    let i=group.x;
    let order=fx_sources[i].merge;
    if order.x==0u {return;}
    let n=order.y;
    let cuts=u32(fx_sources[i].slabs.w)+1u;
    if i==order.z && (lane==0u || (fx_sources[i].slabs.y>0.0 && lane<=cuts)){
        var first=0u;
        var visible=0u;
        for(var j=0u;j<n;j++){
            if fx_sources[j].merge.x==0u {continue;}
            var arg=j;
            if lane>0u {arg=n+j*cuts+lane-1u;}
            visible+=fx_args[arg*8u+1u];
            first+=fx_args[arg*8u+3u];
        }
        let at=(n*(cuts+1u)+lane)*8u;
        fx_args[at]=6u;
        fx_args[at+1u]=visible;
        fx_args[at+2u]=0u;
        fx_args[at+3u]=first;
    }
    if lane>=fx_args[i*8u+1u] {return;}
    let slot=i*256u+lane;
    let z=fx_depth_key(slot);
    var rank=lane;
    for(var j=0u;j<n;j++){
        let other=fx_sources[j].merge;
        if j==i || other.x==0u {continue;}
        var lo=0u;
        var hi=fx_args[j*8u+1u];
        let precedes=other.w<order.w || (other.w==order.w && j<i);
        while lo<hi {
            let mid=(lo+hi)/2u;
            let key=fx_depth_key(j*256u+mid);
            if key<z || (key==z && precedes) {lo=mid+1u;}else{hi=mid;}
        }
        rank+=lo;
    }
    for(var word=0u;word<25u;word++){
        fx_vertices[(n*256u+rank)*25u+word]=fx_vertices[slot*25u+word];
    }
}
