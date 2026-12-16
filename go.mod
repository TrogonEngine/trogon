module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/trogonengine/agents v0.1.0-alpha.6.0.20261216085406-3c821a556f77
	github.com/trogonengine/animation v0.1.0-alpha.1
	github.com/trogonengine/assets v0.1.0-alpha.3.0.20261214171710-e0baa20e9301
	github.com/trogonengine/core v0.1.0-alpha.4.0.20261216120851-501dde87679f
	github.com/trogonengine/diagnostics v0.1.0-alpha.1
	github.com/trogonengine/editor v0.1.0-alpha.5.0.20261216012208-00d57cf359d4
	github.com/trogonengine/effects v0.1.0-alpha.1
	github.com/trogonengine/mixer v0.1.0-alpha.5
	github.com/trogonengine/navigation v0.1.0-alpha.2.0.20261216115441-e86eb7eb3852
	github.com/trogonengine/physics v0.1.0-alpha.4.0.20261216121117-467e29792561
	github.com/trogonengine/playtest v0.1.0-alpha.2
	github.com/trogonengine/procedural v0.1.0-alpha.2
	github.com/trogonengine/render v0.1.0-alpha.7
	github.com/trogonengine/text v0.1.0-alpha.7
	github.com/trogonengine/worlds v0.1.0-alpha.4.0.20261216121726-1d3e83814f5d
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
	github.com/trogonengine/canvas v0.1.0-alpha.1.0.20261215163708-199d1b9a6aa6 // indirect
	github.com/trogonengine/characters v0.1.0-alpha.3 // indirect
	github.com/trogonengine/goffi v0.6.9-0.20261215015804-0008ff855f52 // indirect
	github.com/trogonengine/gpu v0.0.0-20261215163710-fbc50f2bd0f4 // indirect
	github.com/trogonengine/platform v0.56.1-0.20261215210603-f1a72efccca9 // indirect
	github.com/trogonengine/shader v0.22.9-0.20261215015804-fb6441f0084b // indirect
	github.com/trogonengine/ui v0.0.0-20261216012015-01c27dee8dd2 // indirect
	github.com/trogonengine/ui/style v0.0.0-20261216012015-01c27dee8dd2 // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)
