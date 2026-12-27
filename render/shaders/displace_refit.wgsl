// Each workgroup reduces the corners of one contiguous BVH subtree.
// Leaves also publish the current ray triangles in traversal order.
// Nodes never read another workgroup's writes, so the tree needs one pass.
@group(0) @binding(0) var<storage, read> cut_info: array<u32>;
@group(0) @binding(1) var<storage, read> cut_vertices: array<f32>;
@group(0) @binding(2) var<storage, read_write> cut_nodes: array<vec4<u32>>;
@group(0) @binding(3) var<storage, read_write> cut_triangles: array<vec4<u32>>;

var<workgroup> cut_low: array<vec3<f32>,64>;
var<workgroup> cut_high: array<vec3<f32>,64>;

fn cut_normal(v:vec3<f32>) -> u32 {
    let sum=dot(abs(v),vec3<f32>(1.0));
    if sum==0.0 {return 0u;}
    var xy=v.xy/sum;
    if v.z<0.0 {
        xy=(1.0-abs(xy.yx))*select(vec2<f32>(1.0),vec2<f32>(-1.0),xy<vec2<f32>(0.0));
    }
    return pack2x16snorm(xy);
}

@compute @workgroup_size(64)
fn cs_cut_refit(@builtin(workgroup_id) group:vec3<u32>,
                @builtin(num_workgroups) groups:vec3<u32>,
                @builtin(local_invocation_index) lane:u32) {
    let node=group.x+groups.x*group.y;
    let count=cut_info[3];
    if node>=count {return;}
    let at=4u+4u*node;
    let first=cut_info[at];
    let end=cut_info[at+1u];
    let left=cut_info[at+2u];
    let leaf=cut_info[at+3u];
    var low=vec3<f32>(3e38);
    var high=-low;
    for(var i=first+lane; i<end; i+=64u) {
        let v=cut_info[4u+4u*count+i]*cut_info[2];
        let p=vec3<f32>(cut_vertices[v],cut_vertices[v+1u],cut_vertices[v+2u]);
        low=min(low,p);
        high=max(high,p);
        if leaf>0u {
            let n=vec3<f32>(cut_vertices[v+3u],cut_vertices[v+4u],cut_vertices[v+5u]);
            cut_triangles[cut_info[1]*3u+i]=vec4<u32>(bitcast<vec3<u32>>(p),cut_normal(n));
        }
    }
    cut_low[lane]=low;
    cut_high[lane]=high;
    for(var span=32u;span>0u;span/=2u) {
        workgroupBarrier();
        if lane<span {
            cut_low[lane]=min(cut_low[lane],cut_low[lane+span]);
            cut_high[lane]=max(cut_high[lane],cut_high[lane+span]);
        }
    }
    if lane==0u {
        let j=2u*(cut_info[0]+node);
        cut_nodes[j]=vec4<u32>(bitcast<vec3<u32>>(cut_low[0]),left);
        cut_nodes[j+1u]=vec4<u32>(bitcast<vec3<u32>>(cut_high[0]),leaf);
    }
}
