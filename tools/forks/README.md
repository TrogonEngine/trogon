# Trogon dependency forks

| Fork | Upstream |
| --- | --- |
| [audio](https://github.com/TrogonEngine/audio) | [gogpu/audio](https://github.com/gogpu/audio) |
| [ui](https://github.com/TrogonEngine/ui) | [gogpu/ui](https://github.com/gogpu/ui) |
| [gogpu](https://github.com/TrogonEngine/gogpu) | [gogpu/gogpu](https://github.com/gogpu/gogpu) |
| [wgpu](https://github.com/TrogonEngine/wgpu) | [gogpu/wgpu](https://github.com/gogpu/wgpu) |
| [shader](https://github.com/TrogonEngine/shader) | [gogpu/naga](https://github.com/gogpu/naga) |
| [goffi](https://github.com/TrogonEngine/goffi) | [go-webgpu/goffi](https://github.com/go-webgpu/goffi) |

Keep each fork's original module path and use focused branches for upstream pull requests. The SDK selects all six forks with version-specific replacements in [go.mod](../../go.mod). Applications must copy the relevant replacements into their own `go.mod`. For example, `github.com/gogpu/naga` resolves to `github.com/trogonengine/shader`. Keep module paths lowercase. The independent [audio3d](https://github.com/TrogonEngine/audio3d) module is imported directly.

The historical [Metal callback patch](wgpu/patches/0001-metal-delete-block-pointer-entries.patch) was merged in [wgpu#475](https://github.com/gogpu/wgpu/pull/475). Check the targeted release with [patchstatus.sh](patchstatus.sh) before carrying a local patch. A result of UPSTREAM means the fix is already present. NEEDED requires review and CONFLICT requires reworking the patch against that release.

Run checks locally. Before updating a pin, test the consumer with GOWORK=off and compare the game replays against the candidate revision.
