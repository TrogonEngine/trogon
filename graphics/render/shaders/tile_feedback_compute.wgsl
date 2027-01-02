// Drawn after deformation against the single-sample opaque depth buffer.
// Each mip occupies a disjoint range in a packed feedback bitset.
@group(0) @binding(0) var tile_ids: texture_2d<f32>;
@group(0) @binding(1) var<storage,read_write> tile_bits: array<atomic<u32>>;

@compute @workgroup_size(8,8)
fn cs_tiles(@builtin(global_invocation_id) id:vec3<u32>){
    if any(id.xy>=textureDimensions(tile_ids)){return;}
    let v=vec4<u32>(textureLoad(tile_ids,vec2<i32>(id.xy),0));
    let side=v.w>>v.z;
    if side<=1u || any(v.xy>=vec2<u32>(side)){return;}
    let offset=4u*(v.w*v.w-side*side)/3u;
    let bit=offset+v.y*side+v.x;
    atomicOr(&tile_bits[bit/32u],1u<<(bit%32u));
}
