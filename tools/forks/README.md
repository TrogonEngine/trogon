# Trogon dependency forks

| Fork | Upstream |
| --- | --- |
| [audio](https://github.com/TrogonEngine/audio) | [gogpu/audio](https://github.com/gogpu/audio) |
| [ui](https://github.com/TrogonEngine/ui) | [gogpu/ui](https://github.com/gogpu/ui) |
| [platform](https://github.com/TrogonEngine/platform) | [gogpu/gogpu](https://github.com/gogpu/gogpu) |
| [gpu](https://github.com/TrogonEngine/gpu) | [gogpu/wgpu](https://github.com/gogpu/wgpu) |
| [shader](https://github.com/TrogonEngine/shader) | [gogpu/naga](https://github.com/gogpu/naga) |
| [goffi](https://github.com/TrogonEngine/goffi) | [go-webgpu/goffi](https://github.com/go-webgpu/goffi) |

Keep upstream imports. Copy the matching `replace` lines from the [SDK](../../go.mod) to your application. Import [audio3d](https://github.com/TrogonEngine/audio3d) directly.

Before changing a pin, test with `GOWORK=off` and compare game replays. Check patches with [patchstatus.sh](patchstatus.sh). The [Metal fix](wgpu/patches/0001-metal-delete-block-pointer-entries.patch) landed in [wgpu#475](https://github.com/gogpu/wgpu/pull/475).
