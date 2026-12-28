# Native GPU roadmap

[platform](https://github.com/TrogonEngine/platform) handles windowing, input and presentation. [gpu](https://github.com/TrogonEngine/gpu) provides graphics and compute backends. The native API will target Vulkan first and keep WebGPU available for browsers.

1. **Measure first.** Compare windowed and headless capabilities on the same adapter. Track draw counts and frame times in [Waterworks](https://trogonengine.github.io/docs/waterworks/).
2. **Prototype on Vulkan.** Move window device creation from `platform` to `gpu` and expose memory and synchronization controls. Keep scene passes in [render](https://github.com/TrogonEngine/trogon/tree/main/render) and compile WGSL to SPIR-V with [shader](https://github.com/TrogonEngine/shader).
3. **Verify and expand.** Verify that culling preserves every pixel. Compare draw counts and require no regression in p99 frame time on the same route. Then bring the API to Direct3D 12 and Metal. Keep software rendering and headless tests.
