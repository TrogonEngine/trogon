module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/go-text/typesetting v0.3.5
	github.com/gogpu/audio v0.1.0
	github.com/gogpu/gg v0.52.9
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/trogonengine/agents v0.0.0-20261212224443-37f5b3e9d601
	github.com/trogonengine/animation v0.0.0-20261212224027-b1d705812a35
	github.com/trogonengine/assets v0.0.0-20261212224027-9776d0908d53
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc
	github.com/trogonengine/core v0.0.0-20261212223907-65a733c78d64
	github.com/trogonengine/editor v0.0.0-20261212224330-be0e07ddbdb3
	github.com/trogonengine/navigation v0.0.0-20261212224027-810325c2009b
	github.com/trogonengine/physics v0.0.0-20261212224027-b701ad2f861e
	github.com/trogonengine/playtest v0.0.0-20261212223907-54fdf2164d59
	github.com/trogonengine/render v0.0.0-20261212224027-e77aa1039cdd
	golang.org/x/image v0.45.0
	golang.org/x/sys v0.47.0
	golang.org/x/text v0.41.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.5.5 // indirect
	github.com/gogpu/gogpu v0.56.0 // indirect
	github.com/gogpu/gpucontext v0.32.1 // indirect
	github.com/gogpu/gputypes v0.9.2 // indirect
	github.com/gogpu/naga v0.22.7 // indirect
	github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 // indirect
	github.com/gogpu/wgpu v0.35.6 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
)

replace github.com/gogpu/audio => github.com/trogonengine/audio v0.1.1-0.20261212161228-36485a34c398

// IME carries U7a and U7b (docs/upstream in trogon). Version-specific so the
// ./gogpu and ./ui workspace modules still take precedence.
replace github.com/gogpu/gogpu v0.56.0 => github.com/trogonengine/gogpu v0.56.1-0.20261212234130-0b6515722c3d

replace github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 => github.com/trogonengine/ui v0.0.0-20261212234130-7583fa3af324

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)
