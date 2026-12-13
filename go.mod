module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/trogonengine/agents v0.0.0-20261213023932-24c090ce2b99
	github.com/trogonengine/animation v0.0.0-20261213011710-31412a19754f
	github.com/trogonengine/assets v0.0.0-20261213031254-d59ef9b8f239
	github.com/trogonengine/core v0.0.0-20261213010916-26ec47ad9a0d
	github.com/trogonengine/diagnostics v0.1.0-alpha.1
	github.com/trogonengine/editor v0.0.0-20261213023808-dc21b0b2b128
	github.com/trogonengine/effects v0.1.0-alpha.1
	github.com/trogonengine/mixer v0.1.0-alpha.1
	github.com/trogonengine/navigation v0.0.0-20261213011710-baa024ec22e0
	github.com/trogonengine/physics v0.0.0-20261213011710-1fd163b4c956
	github.com/trogonengine/playtest v0.0.0-20261213010916-4f7a5c2a59da
	github.com/trogonengine/render v0.0.0-20261213105658-0161d5bfcb4f
	github.com/trogonengine/text v0.1.0-alpha.1
	golang.org/x/sys v0.47.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.6.0 // indirect
	github.com/gogpu/audio v0.1.0 // indirect
	github.com/gogpu/gg v0.52.9 // indirect
	github.com/gogpu/gogpu v0.56.0 // indirect
	github.com/gogpu/gpucontext v0.32.1 // indirect
	github.com/gogpu/gputypes v0.9.2 // indirect
	github.com/gogpu/naga v0.22.8 // indirect
	github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 // indirect
	github.com/gogpu/wgpu v0.35.6 // indirect
	github.com/jfreymuth/oggvorbis v1.0.6 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc // indirect
	github.com/trogonengine/ui/style v0.0.0-20261213022205-2279a747a28d // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)

// Use the TrogonEngine forks at these versions so workspace checkouts still take precedence.
replace (
	github.com/go-webgpu/goffi v0.6.8 => github.com/trogonengine/goffi v0.6.9-0.20261213003626-41d17de267ef
	github.com/gogpu/audio v0.1.0 => github.com/trogonengine/audio v0.1.1-0.20261213010211-7a941c2696e0
	github.com/gogpu/gogpu v0.56.0 => github.com/trogonengine/platform v0.56.1-0.20261213105035-4047a9d0f698
	github.com/gogpu/naga v0.22.8 => github.com/trogonengine/shader v0.22.9-0.20261213003058-c7d3a4fd8451
	github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 => github.com/trogonengine/ui v0.0.0-20261213023417-4880990b6629
	github.com/gogpu/wgpu v0.35.6 => github.com/trogonengine/gpu v0.0.0-20261213142409-55cd78ebe38a
)
