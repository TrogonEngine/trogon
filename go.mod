module github.com/trogonengine/trogon

go 1.27.0

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/trogonengine/agents v0.1.0-alpha.6.0.20261216115334-dd21b1c6759b
	github.com/trogonengine/animation v0.1.0-alpha.2.0.20261216123349-02ef44732b67
	github.com/trogonengine/assets v0.1.0-alpha.4.0.20261216114718-b7ca8b5510f9
	github.com/trogonengine/characters v0.1.0-alpha.4.0.20261216124016-8b5d516da78c
	github.com/trogonengine/core v0.1.0-alpha.4.0.20261216131011-13a8b1a1b047
	github.com/trogonengine/diagnostics v0.1.0-alpha.2.0.20261216115412-5e9e6620761e
	github.com/trogonengine/editor v0.1.0-alpha.5.0.20261216122153-dc26321be3cf
	github.com/trogonengine/effects v0.1.0-alpha.1
	github.com/trogonengine/mixer v0.1.0-alpha.5
	github.com/trogonengine/navigation v0.1.0-alpha.2.0.20261216130858-b894db24da7d
	github.com/trogonengine/physics v0.1.0-alpha.4.0.20261216125131-e5721a9dcb80
	github.com/trogonengine/playtest v0.1.0-alpha.2
	github.com/trogonengine/procedural v0.1.0-alpha.2
	github.com/trogonengine/render v0.1.0-alpha.7.0.20261216131350-bb7ba32a9ec0
	github.com/trogonengine/text v0.1.0-alpha.7
	github.com/trogonengine/worlds v0.1.0-alpha.4.0.20261216125137-47b68a40aec8
	golang.org/x/sys v0.47.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.6.0 // indirect
	github.com/gogpu/gpucontext v0.32.3 // indirect
	github.com/gogpu/gputypes v0.9.3 // indirect
	github.com/jfreymuth/oggvorbis v1.0.6 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/trogonengine/audio v0.1.1-0.20261215015809-de044d08afac // indirect
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc // indirect
	github.com/trogonengine/canvas v0.1.0-alpha.1.0.20261215163708-199d1b9a6aa6 // indirect
	github.com/trogonengine/goffi v0.6.9-0.20261216030932-c763cf27edd2 // indirect
	github.com/trogonengine/gpu v0.0.0-20261216011559-cb526fb349e3 // indirect
	github.com/trogonengine/platform v0.56.1-0.20261216115945-fbe4ac4a9646 // indirect
	github.com/trogonengine/shader v0.22.9-0.20261216015028-63dc5f82193c // indirect
	github.com/trogonengine/ui v0.0.0-20261216121340-232c0dc6ff4e // indirect
	github.com/trogonengine/ui/style v0.0.0-20261216121340-232c0dc6ff4e // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)
