// Cluster culling (god3.cull, decision 0018): for each instance of a mesh
// with meshlets, every meshlet is tested against the view's frustum and
// its normal cone, and the visible ones copy their indices to the
// instance's range of cull_out, whose DrawIndexedIndirect arguments
// (cull_args, five words a job: index count, instance count, first index,
// base vertex, first instance) count them. cs_reset zeroes the counts
// first, so each view starts afresh.
//
// With occlusion culling, it runs in two phases. cs_cull (before the
// depth prepass) keeps only the meshlets the view drew last frame. The
// prepass draws them, and a depth pyramid is built from its depth. Then
// cs_cull_late tests every meshlet against the pyramid, records which are
// visible for next frame, and appends the visible ones cs_cull left out;
// they are counted again in a second set of arguments, after the first
// (job n + j), which the prepass draws in a second pass. The first set
// then counts both, for the opaque pass.
#include "frame.wgsl"
#include "cull_compute.wgsl"
#include "occlusion_compute.wgsl"

@compute @workgroup_size(64)
fn cs_reset(@builtin(global_invocation_id) id: vec3<u32>) {
    if (id.x < arrayLength(&cull_jobs)) {
        atomicStore(&cull_args[id.x * 5u], 0u);
    }
}

// cs_late_setup starts the late arguments after the meshlets cs_cull kept.
@compute @workgroup_size(64)
fn cs_late_setup(@builtin(global_invocation_id) id: vec3<u32>) {
    let n = arrayLength(&cull_jobs);
    if (id.x < n) {
        let late = (n + id.x) * 5u;
        atomicStore(&cull_args[late], 0u);
        atomicStore(&cull_args[late + 2u], cull_jobs[id.x].meshlets.z + atomicLoad(&cull_args[id.x * 5u]));
    }
}

#include "hzb_test.wgsl"

// All the meshlet's triangles face away. The test runs in the mesh's own
// space: an uneven scale changes the angles between the normals, so the baked
// cone does not hold in the world.
fn faces_away(job: CullJob, m: CullMeshlet) -> bool {
    let a = job.transform[0].xyz;
    let b = job.transform[1].xyz;
    let c = job.transform[2].xyz;
    let x = cross(b, c);
    let det = dot(a, x);
    if (m.cone.w >= 1.0 || det == 0.0) {
        return false;
    }
    // The eye of a parallel view is a direction, the same from every point.
    let parallel = frame.proj[3].w != 0.0;
    let back = vec3<f32>(frame.view[0].z, frame.view[1].z, frame.view[2].z);
    let to_eye = select(frame.camera_pos.xyz - job.transform[3].xyz, back, parallel);
    let eye = vec3<f32>(dot(x, to_eye), dot(cross(c, a), to_eye), dot(cross(a, b), to_eye)) / det;
    let look = select(m.apex.xyz, vec3<f32>(0.0), parallel) - eye;
    return dot(normalize(look), m.cone.xyz) >= m.cone.w;
}

// The meshlet's sphere in world space, or w < 0 when it is outside the
// frustum or all its triangles face away.
fn test(job: CullJob, m: CullMeshlet) -> vec4<f32> {
    let c = (job.transform * vec4<f32>(m.sphere.xyz, 1.0)).xyz;
    let r = m.sphere.w * job.scale.x;
    if (outside(c, r) || faces_away(job, m)) {
        return vec4<f32>(c, -1.0);
    }
    return vec4<f32>(c, r);
}

// emit appends the meshlet's indices to job j's output; late also counts
// them in the job's late arguments.
fn emit(j: u32, job: CullJob, m: CullMeshlet, late: bool) {
    let n = m.range.y;
    let at = atomicAdd(&cull_args[j * 5u], n);
    if (late) {
        atomicAdd(&cull_args[(arrayLength(&cull_jobs) + j) * 5u], n);
    }
    let src = job.meshlets.w + m.range.x;
    let dst = job.meshlets.z + at;
    for (var i = 0u; i < n; i = i + 1u) {
        cull_out[dst + i] = cull_indices[src + i];
    }
}

// history is true when occ_visible holds last frame's visibility, which
// the first phase draws.
fn history() -> bool {
    return occ_info.params.z == 1u && occ_info.params.y == 1u;
}

@compute @workgroup_size(64)
fn cs_cull(@builtin(workgroup_id) wg: vec3<u32>, @builtin(local_invocation_index) li: u32) {
    let j = wg.y + wg.z * 65535u;
    if (j >= arrayLength(&cull_jobs)) {
        return;
    }
    let job = cull_jobs[j];
    let k = wg.x * 64u + li;
    if (k >= job.meshlets.y) {
        return;
    }
    let m = cull_meshlets[job.meshlets.x + k];
    if (test(job, m).w < 0.0) {
        return;
    }
    if (history() && occ_visible[job.visible.x + k] == 0u) {
        return; // hidden last frame: left for cs_cull_late
    }
    emit(j, job, m, false);
}

@compute @workgroup_size(64)
fn cs_cull_late(@builtin(workgroup_id) wg: vec3<u32>, @builtin(local_invocation_index) li: u32) {
    let j = wg.y + wg.z * 65535u;
    if (j >= arrayLength(&cull_jobs)) {
        return;
    }
    let job = cull_jobs[j];
    let k = wg.x * 64u + li;
    if (k >= job.meshlets.y) {
        return;
    }
    let m = cull_meshlets[job.meshlets.x + k];
    let v = job.visible.x + k;
    let drawn = !history() || occ_visible[v] != 0u;
    let s = test(job, m);
    if (s.w < 0.0) {
        occ_visible[v] = 0u;
        return;
    }
    if (occluded(s.xyz, s.w)) {
        occ_visible[v] = 0u;
        return;
    }
    occ_visible[v] = 1u;
    if (!drawn) {
        emit(j, job, m, true);
    }
}
