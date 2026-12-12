module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/fsnotify/fsnotify v1.10.1
	github.com/go-gl/mathgl v1.2.0
	github.com/go-text/typesetting v0.3.5
	github.com/gogpu/audio v0.1.0
	github.com/gogpu/gg v0.52.9
	github.com/gogpu/gogpu v0.56.0
	github.com/gogpu/gpucontext v0.32.1
	github.com/gogpu/gputypes v0.9.2
	github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7
	github.com/gogpu/wgpu v0.35.6
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/mlange-42/ark v0.8.3
	github.com/qmuntal/gltf v0.29.0
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc
	golang.org/x/image v0.45.0
	golang.org/x/sys v0.47.0
	golang.org/x/text v0.41.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.5.5 // indirect
	github.com/gogpu/naga v0.22.7 // indirect
)

replace github.com/gogpu/audio => github.com/trogonengine/audio v0.1.1-0.20261212161228-36485a34c398
