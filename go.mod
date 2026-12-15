module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/trogonengine/agents v0.1.0-alpha.5.0.20261215163526-e41527df0864
	github.com/trogonengine/animation v0.1.0-alpha.1
	github.com/trogonengine/assets v0.1.0-alpha.3.0.20261214171710-e0baa20e9301
	github.com/trogonengine/core v0.1.0-alpha.2
	github.com/trogonengine/diagnostics v0.1.0-alpha.1
	github.com/trogonengine/editor v0.1.0-alpha.4.0.20261215163526-5b597bbd53cc
	github.com/trogonengine/effects v0.1.0-alpha.1
	github.com/trogonengine/mixer v0.1.0-alpha.3.0.20261215015819-3304940eae39
	github.com/trogonengine/navigation v0.1.0-alpha.1
	github.com/trogonengine/physics v0.1.0-alpha.3
	github.com/trogonengine/playtest v0.1.0-alpha.2
	github.com/trogonengine/render v0.1.0-alpha.5.0.20261215163448-ecda95a8c5fd
	github.com/trogonengine/text v0.1.0-alpha.6.0.20261215163525-a81a6d8aebed
	golang.org/x/sys v0.47.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.6.0 // indirect
	github.com/gogpu/gpucontext v0.32.1 // indirect
	github.com/gogpu/gputypes v0.9.2 // indirect
	github.com/jfreymuth/oggvorbis v1.0.6 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/trogonengine/audio v0.1.1-0.20261215015809-de044d08afac // indirect
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc // indirect
	github.com/trogonengine/canvas v0.52.10-0.20261215162609-ffebc86343c3 // indirect
	github.com/trogonengine/characters v0.1.0-alpha.3 // indirect
	github.com/trogonengine/gameui v0.1.0-alpha.2.0.20261214100600-705941166592 // indirect
	github.com/trogonengine/goffi v0.6.9-0.20261215015804-0008ff855f52 // indirect
	github.com/trogonengine/gpu v0.0.0-20261215163406-431d74e736a7 // indirect
	github.com/trogonengine/platform v0.56.1-0.20261215163444-dbfb984020a6 // indirect
	github.com/trogonengine/procedural v0.1.0-alpha.2 // indirect
	github.com/trogonengine/shader v0.22.9-0.20261215015804-fb6441f0084b // indirect
	github.com/trogonengine/ui v0.0.0-20261215163451-336a41d7c869 // indirect
	github.com/trogonengine/ui/style v0.0.0-20261213022205-2279a747a28d // indirect
	github.com/trogonengine/worlds v0.1.0-alpha.2 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)
