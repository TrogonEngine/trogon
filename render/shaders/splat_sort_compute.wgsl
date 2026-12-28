#include "types.wgsl"
#include "depth_key.wgsl"
#include "ply_bounds.wgsl"

@group(0) @binding(0) var<uniform> camera: Frame;
@group(0) @binding(1) var look_texture: texture_2d<f32>;
@group(0) @binding(2) var<storage,read_write> pairs: array<vec2<u32>>;
@group(0) @binding(3) var<storage,read_write> bins: array<u32>;
@group(0) @binding(4) var<storage,read_write> indices: array<u32>;
@group(0) @binding(5) var<storage,read_write> draw: array<atomic<u32>>;

// Each tile stages its local order in the second stream. Full precision signed
// depth and stable scatter preserve PLY order at coincident centres.
@compute @workgroup_size(256)
fn cs_keys(@builtin(global_invocation_id) id: vec3<u32>) {
    let i = id.x;
    if i == 0u {
        atomicStore(&draw[0], 6u);
        atomicStore(&draw[1], 0u);
        atomicStore(&draw[2], 0u);
        atomicStore(&draw[3], 0u);
        atomicStore(&draw[4], 0u);
    }
    if i >= ply(3u) { return; }
    let base = ply(1u) + 4u*i;
    let chunk = 4u + (i/256u)*ply(0u);
    let pos = ply_range(chunk,ply_unit(ply(base)));
    let scale = exp(ply_range(chunk+6u,ply_unit(ply(base+2u))));
    let eye = camera.view * vec4<f32>(pos,1.0);
    let s = vec4<f32>(eye.xyz,3.0*max(max(scale.x,scale.y),scale.z));
    let rows = transpose(camera.proj);
    let x = rows[0] - camera.temporal_jitter.x * rows[3];
    let y = rows[1] - camera.temporal_jitter.y * rows[3];
    let hidden = (ply(base+3u)&255u)==0u ||
        sort_outside(rows[3]+x,s) || sort_outside(rows[3]-x,s) ||
        sort_outside(rows[3]+y,s) || sort_outside(rows[3]-y,s) ||
        sort_outside(rows[2],s) || sort_outside(rows[3]-rows[2],s);
    pairs[i] = vec2<u32>(select(sort_depth(eye.z),0xffffffffu,hidden),i);
}

var<workgroup> tile: array<vec2<u32>,256>;
var<workgroup> order: array<u32,256>;
var<workgroup> starts: array<u32,256>;
var<workgroup> ends: array<u32,256>;
var<workgroup> visible: atomic<u32>;

// One thread owns each compare/exchange pair. Break ties by input
// lane so each radix pass retains the ordering from the previous byte.
@compute @workgroup_size(256)
fn cs_count(@builtin(local_invocation_index) lane:u32,@builtin(workgroup_id) group:vec3<u32>) {
    let base = group.x*256u;
    let i = base+lane;
    let n = ply(3u);
    let shift = atomicLoad(&draw[4])*8u;
    if lane==0u { atomicStore(&visible,0u); }
    starts[lane] = 0u;
    ends[lane] = 0u;
    order[lane] = 0xffffffffu;
    workgroupBarrier();
    if i<n {
        let pair = pairs[i];
        tile[lane] = pair;
        order[lane] = (((pair.x>>shift)&255u)<<8u) | lane;
        if shift==0u && pair.x!=0xffffffffu { atomicAdd(&visible,1u); }
    }
    workgroupBarrier();
    for(var size=2u;size<=256u;size*=2u) {
        for(var stride=size/2u;stride>0u;stride/=2u) {
            if lane<128u {
                let a = (lane/stride)*2u*stride + lane%stride;
                let b = a+stride;
                let l = order[a];
                let r = order[b];
                if (l>r)==((a&size)==0u) {
                    order[a] = r;
                    order[b] = l;
                }
            }
            workgroupBarrier();
        }
    }
    let digit = order[lane]>>8u;
    if i<n {
        if lane==0u || (order[lane-1u]>>8u)!=digit { starts[digit] = lane; }
        if lane==255u || (order[lane+1u]>>8u)!=digit { ends[digit] = lane+1u; }
    }
    workgroupBarrier();
    bins[i] = ends[lane]-starts[lane];
    if lane==0u && shift==0u { atomicAdd(&draw[1],atomicLoad(&visible)); }
    if i<n {
        // The 24-bit source index leaves the high byte for the local rank.
        let sorted = tile[order[lane]&255u];
        pairs[i+n] = vec2<u32>(sorted.x,sorted.y|((lane-starts[digit])<<24u));
    }
}

var<workgroup> sums: array<u32,256>;

// One lane per digit. The first scan finds local group offsets within
// that digit. The second finds the base of the digit in the whole cloud.
@compute @workgroup_size(256)
fn cs_prefix(@builtin(local_invocation_index) lane:u32) {
    let end = ((ply(3u)+255u)/256u)*256u;
    var sum = 0u;
    for (var i=lane; i<end; i+=256u) {
        let count = bins[i];
        bins[i] = sum;
        sum += count;
    }
    sums[lane] = sum;
    workgroupBarrier();
    for (var d=1u; d<256u; d*=2u) {
        let prev = sums[lane-min(lane,d)];
        workgroupBarrier();
        if lane>=d { sums[lane] += prev; }
        workgroupBarrier();
    }
    bins[end+lane] = sums[lane]-sum;
    if lane==0u { atomicAdd(&draw[4],1u); }
}

@compute @workgroup_size(256)
fn cs_scatter(@builtin(local_invocation_index) lane:u32,@builtin(workgroup_id) group:vec3<u32>) {
    let start = group.x*256u;
    let i = start+lane;
    let n = ply(3u);
    if i>=n { return; }
    let pair = pairs[i+n];
    let round_index = atomicLoad(&draw[4])-1u;
    let digit = (pair.x>>(round_index*8u))&255u;
    let idx = pair.y & 0xffffffu;
    let end = ((n+255u)/256u)*256u;
    let dst = bins[end+digit] + bins[start+digit] + (pair.y>>24u);
    if round_index==3u {
        indices[dst] = idx;
    } else {
        pairs[dst] = vec2<u32>(pair.x,idx);
    }
}
