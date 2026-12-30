# Trogon dependency forks

| Fork | Upstream |
| --- | --- |
| [audio](https://github.com/TrogonEngine/audio) | [gogpu/audio](https://github.com/gogpu/audio) |
| [canvas](https://github.com/TrogonEngine/canvas) | [gogpu/gg](https://github.com/gogpu/gg) |
| [ui](https://github.com/TrogonEngine/ui) | [gogpu/ui](https://github.com/gogpu/ui) |
| [platform](https://github.com/TrogonEngine/platform) | [gogpu/gogpu](https://github.com/gogpu/gogpu) |
| [gpu](https://github.com/TrogonEngine/gpu) | [gogpu/wgpu](https://github.com/gogpu/wgpu) |
| [shader](https://github.com/TrogonEngine/shader) | [gogpu/naga](https://github.com/gogpu/naga) |
| [goffi](https://github.com/TrogonEngine/goffi) | [go-webgpu/goffi](https://github.com/go-webgpu/goffi) |

Use the `github.com/trogonengine/...` path for every import of a fork.
For example, import `github.com/trogonengine/gpu` throughout your application.
Go resolves these modules without `replace` directives. Mixing the fork and
upstream imports gives you two distinct sets of types. See the
[module guide](../../docs/guides/modules.md#fork-dependencies) for local development.

Before changing a pin, compare game replays with the workspace disabled.
From the SDK root, check the [Metal fix](wgpu/patches/0001-metal-delete-block-pointer-entries.patch)
against the version selected by [go.mod](../../go.mod).

```sh
gpu=github.com/trogonengine/gpu
version=$(GOWORK=off go list -m -f '{{.Version}}' "$gpu")
GOWORK=off bash tools/forks/patchstatus.sh "$gpu" "$version" tools/forks/wgpu/patches/*.patch
```

The fix landed in [wgpu#475](https://github.com/gogpu/wgpu/pull/475).
`UPSTREAM` means the selected source already contains the patch.
`NEEDED` means it still applies. For `CONFLICT`, inspect the current callbacks
before changing the patch. The directory retains the upstream name `wgpu`.

## Optional Go runtime

[Build Studio with the Trogon Go runtime](go/README.md) to inspect the heap
blocks referenced by each scene object. The regular SDK uses standard Go.
