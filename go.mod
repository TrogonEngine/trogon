module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/go-text/typesetting v0.3.5
	github.com/gogpu/audio v0.1.0
	github.com/gogpu/gg v0.52.9
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/trogonengine/agents v0.0.0-20261213010214-96f4b67423b6
	github.com/trogonengine/animation v0.0.0-20261213005801-5af3ebfc2d38
	github.com/trogonengine/assets v0.0.0-20261213005801-a0c478898bb5
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc
	github.com/trogonengine/core v0.0.0-20261213005801-7c5267203d27
	github.com/trogonengine/editor v0.0.0-20261213010214-f6da6d2ed864
	github.com/trogonengine/navigation v0.0.0-20261213005801-a7e7e6ed61e7
	github.com/trogonengine/physics v0.0.0-20261213005801-7e649bccb132
	github.com/trogonengine/playtest v0.0.0-20261213005230-76e82de48ea0
	github.com/trogonengine/render v0.0.0-20261213010214-836ce5596e83
	golang.org/x/image v0.45.0
	golang.org/x/sys v0.47.0
	golang.org/x/text v0.41.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.6.0 // indirect
	github.com/gogpu/gogpu v0.56.0 // indirect
	github.com/gogpu/gpucontext v0.32.1 // indirect
	github.com/gogpu/gputypes v0.9.2 // indirect
	github.com/gogpu/naga v0.22.8 // indirect
	github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 // indirect
	github.com/gogpu/wgpu v0.35.6 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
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
	github.com/gogpu/gogpu v0.56.0 => github.com/trogonengine/gogpu v0.56.1-0.20261213010213-01615ca738a6
	github.com/gogpu/naga v0.22.8 => github.com/trogonengine/naga v0.22.9-0.20261213003058-c7d3a4fd8451
	github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 => github.com/trogonengine/ui v0.0.0-20261213010213-0430de5179dd
	github.com/gogpu/wgpu v0.35.6 => github.com/trogonengine/wgpu v0.0.0-20261213010212-83589620f3d0
)
