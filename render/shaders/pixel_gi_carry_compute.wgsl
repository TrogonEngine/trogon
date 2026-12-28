// Takes the light of per-pixel GI into a buffer with room for another number
// of transparent layers. The sections both have start at the same words.
@group(0) @binding(0) var<storage, read> pg_before: array<u32>;
@group(0) @binding(1) var<storage, read_write> pg_after: array<u32>;

const SPAN: u32 = 64u; // words an invocation

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) id: vec3<u32>) {
    let end = min(arrayLength(&pg_before), arrayLength(&pg_after));
    let first = 64u + id.x*SPAN; // this frame's header stays
    for (var i = first; i < min(first + SPAN, end); i++) { pg_after[i] = pg_before[i]; }
}
