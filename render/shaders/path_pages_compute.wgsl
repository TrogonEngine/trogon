// Continuation of the same logical address space for devices whose
// per-buffer limit is smaller than the working set. The first buffer
// contains the full header, LTC coefficients and alias table.
@group(1) @binding(16) var<storage, read_write> path_page_a: array<u32>;
@group(1) @binding(17) var<storage, read_write> path_page_b: array<u32>;
@group(1) @binding(18) var<storage, read_write> path_page_c: array<u32>;

fn path_page_read(i:u32, span:u32) -> u32 {
    if i < 2u*span { return path_page_a[i-span]; }
    if i < 3u*span { return path_page_b[i-2u*span]; }
    return path_page_c[i-3u*span];
}

fn path_page_write(i:u32, span:u32, value:u32) {
    if i < 2u*span { path_page_a[i-span]=value; }
    else if i < 3u*span { path_page_b[i-2u*span]=value; }
    else { path_page_c[i-3u*span]=value; }
}
