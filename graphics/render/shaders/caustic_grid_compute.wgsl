// Read the same landings as the raster splats. Write an independent,
// bounded, world-space estimate into the traced view's storage buffer.
@group(0) @binding(0) var<storage,read> beam_landings: array<u32>;
@group(0) @binding(1) var<storage,read_write> beam_bins: array<atomic<u32>>;
#include "caustic_hash.wgsl"
#include "caustics_data.wgsl"
fn caustic_word(i:u32)->u32 { return beam_landings[i]; }

fn beam_mix(x:u32)->u32 {
    var h=(x^(x>>16u))*0x7feb352du;
    h=(h^(h>>15u))*0x846ca68bu;
    return h^(h>>16u);
}

@compute @workgroup_size(64)
fn cs_beam_clear(@builtin(global_invocation_id) id:vec3<u32>){
    let at=atomicLoad(&beam_bins[39])+9u*id.x;
    atomicStore(&beam_bins[at],0u);
    atomicStore(&beam_bins[at+1u],0u);
}

@compute @workgroup_size(64)
fn cs_beam_bin(@builtin(global_invocation_id) id:vec3<u32>){
    let photon=CAUSTIC_PHOTONS+8u*id.x;
    if caustic_word(photon+7u)==0u {return;}
    let scale=bitcast<f32>(atomicLoad(&beam_bins[45]));
    let cell=bitcast<vec3<u32>>(vec3<i32>(floor(caustic_row(photon).xyz*scale)));
    let hash=beam_mix(id.x+caustic_word(4u)*0x9e3779b9u);
    let bin=beam_bucket(cell,atomicLoad(&beam_bins[44]))+(hash&7u);
    let at=atomicLoad(&beam_bins[39])+9u*bin;
    // Independent random priorities choose a representative without
    // relying on invocation order. The low 20 bits address up to 2^20.
    atomicAdd(&beam_bins[at],1u);
    atomicMax(&beam_bins[at+1u],(hash&0xfff00000u)|id.x);
}

@compute @workgroup_size(64)
fn cs_beam_resolve(@builtin(global_invocation_id) id:vec3<u32>){
    let at=atomicLoad(&beam_bins[39])+9u*id.x;
    if atomicLoad(&beam_bins[at])==0u {return;}
    let photon=CAUSTIC_PHOTONS+8u*(atomicLoad(&beam_bins[at+1u])&0xfffffu);
    for(var i=0u;i<7u;i++){
        atomicStore(&beam_bins[at+2u+i],caustic_word(photon+i));
    }
}
