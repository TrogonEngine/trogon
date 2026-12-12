Metal: render pipeline fails when a storage buffer is visible to the fragment stage only ("buffer sizes argument")

**Version:** wgpu v0.35.6, naga v0.22.7, macOS on Intel and Apple Silicon (GitHub's `macos-15-intel` and `macos-latest` runners).

**What happens.** One WGSL module holds a vertex and a fragment shader. The fragment shader reads a read-only storage buffer with a runtime-sized array, and the bind group layout makes the binding visible to `ShaderStageFragment` only. Creating the render pipeline fails:

```
shader requires a buffer sizes argument but no runtime-sized array binding was found
```

It fails the same way with and without `arrayLength()` in the shader. The same code runs on Vulkan and DX12.

**Shader:**

```wgsl
struct VSOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) uv: vec2<f32>,
};
@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> VSOut {
    var out: VSOut;
    let x = f32(i32(i) / 2) * 4.0 - 1.0;
    let y = f32(i32(i) % 2) * 4.0 - 1.0;
    out.pos = vec4<f32>(x, y, 0.5, 1.0);
    out.uv = vec2<f32>((x + 1.0) * 0.5, (1.0 - y) * 0.5);
    return out;
}

struct Palette { colors: array<vec4<f32>>, };
@group(0) @binding(0) var<storage, read> palette: Palette;
@fragment
fn fs_main(in: VSOut) -> @location(0) vec4<f32> {
    let n = 4u; // or arrayLength(&palette.colors): same failure
    return palette.colors[u32(in.pos.x) / 16u % n];
}
```

Bind group layout: one entry, binding 0, `Visibility: gputypes.ShaderStageFragment`, buffer type read-only storage. Pipeline: `vs_main` and `fs_main` from that one module, one RGBA8 target.

**Workaround.** Making the binding visible to `ShaderStageVertex | ShaderStageFragment` works on Metal, and the rendered pixels are correct.

**Guess at the cause.** The buffer-sizes argument seems to be computed for the whole module (where the runtime-sized array exists), but matched against the bindings visible to each stage. For the vertex function, the fragment-only binding is not visible, so the vertex shader asks for a sizes buffer with no runtime-sized binding to fill it. This may belong in naga's MSL backend rather than wgpu.

*This report was prepared with help from an AI coding assistant; the failure is from real CI runs.*
