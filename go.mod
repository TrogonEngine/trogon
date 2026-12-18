module github.com/trogonengine/trogon

go 1.27.0

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/trogonengine/agents v0.1.0-alpha.6.0.20261218170837-52407dbe7096
	github.com/trogonengine/animation v0.1.0-alpha.3.0.20261218140421-d098b12745d2
	github.com/trogonengine/assets v0.1.0-alpha.5.0.20261218195027-d37b70824d09
	github.com/trogonengine/characters v0.1.0-alpha.4.0.20261216143247-2fbe2d60a590
	github.com/trogonengine/core v0.1.0-alpha.5.0.20261218140124-f69366819e03
	github.com/trogonengine/diagnostics v0.1.0-alpha.3
	github.com/trogonengine/editor v0.1.0-alpha.8.0.20261218141433-12502203bde9
	github.com/trogonengine/effects v0.1.0-alpha.1
	github.com/trogonengine/mixer v0.1.0-alpha.5
	github.com/trogonengine/navigation v0.1.0-alpha.3.0.20261218140422-0bdbe2a664c3
	github.com/trogonengine/physics v0.1.0-alpha.5.0.20261218140426-45c489469366
	github.com/trogonengine/playtest v0.1.0-alpha.4.0.20261218140422-70bf7a554013
	github.com/trogonengine/procedural v0.1.0-alpha.4.0.20261218140422-664056d8e5e9
	github.com/trogonengine/render v0.1.0-alpha.8.0.20261218171901-c2f0880fbbf2
	github.com/trogonengine/text v0.1.0-alpha.7
	github.com/trogonengine/worlds v0.1.0-alpha.5.0.20261218140606-557fffd0fbd5
	golang.org/x/image v0.45.0
	golang.org/x/sys v0.47.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/go-webgpu/goffi v0.6.8 // indirect
	github.com/go-webgpu/webgpu v0.6.0 // indirect
	github.com/godbus/dbus/v5 v5.1.0 // indirect
	github.com/gogpu/gpucontext v0.32.3 // indirect
	github.com/gogpu/gputypes v0.9.3 // indirect
	github.com/jfreymuth/oggvorbis v1.0.6 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/trogonengine/audio v0.1.1-0.20261215015809-de044d08afac // indirect
	github.com/trogonengine/audio3d v0.0.0-20261212181327-a01e734bf0cc // indirect
	github.com/trogonengine/canvas v0.1.0-alpha.1.0.20261215163708-199d1b9a6aa6 // indirect
	github.com/trogonengine/goffi v0.6.9-0.20261216030932-c763cf27edd2 // indirect
	github.com/trogonengine/gpu v0.0.0-20261218172507-69771376c279 // indirect
	github.com/trogonengine/mods v0.0.0-20261218195027-a2f5d4f8fe70 // indirect
	github.com/trogonengine/platform v0.56.1-0.20261216115945-fbe4ac4a9646 // indirect
	github.com/trogonengine/shader v0.22.9-0.20261216184844-826964a28c62 // indirect
	github.com/trogonengine/ui v0.0.0-20261217074126-28d173433c3e // indirect
	github.com/trogonengine/ui/style v0.0.0-20261217074126-28d173433c3e // indirect
	golang.org/x/mod v0.38.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)
