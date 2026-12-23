module github.com/trogonengine/trogon

go 1.27.0

toolchain go1.27.1

require (
	github.com/go-gl/mathgl v1.2.0
	github.com/lib/pq v1.10.9
	github.com/pion/stun/v4 v4.0.1
	github.com/pion/turn/v5 v5.1.4
	github.com/trogonengine/agents v0.1.2-0.20261223202938-49b511b4e852
	github.com/trogonengine/animation v0.1.2-0.20261223184115-c80ddbf21acf
	github.com/trogonengine/assets v0.2.1-0.20261223202641-61582e0170a2
	github.com/trogonengine/characters v0.1.2-0.20261223184116-1bb1c731f8f1
	github.com/trogonengine/core v0.2.2-0.20261223202418-4eff05723e50
	github.com/trogonengine/diagnostics v0.1.0
	github.com/trogonengine/editor v0.1.2-0.20261223203920-0b54f581488c
	github.com/trogonengine/effects v0.1.2-0.20261223184116-9ea304003772
	github.com/trogonengine/mixer v0.1.0
	github.com/trogonengine/mods v0.1.0
	github.com/trogonengine/navigation v0.1.0
	github.com/trogonengine/physics v0.1.2-0.20261223202732-5e8eff1adc5d
	github.com/trogonengine/playtest v0.1.0
	github.com/trogonengine/procedural v0.1.0
	github.com/trogonengine/render v0.1.2-0.20261223203242-7a2fbe4efd84
	github.com/trogonengine/text v0.1.1
	github.com/trogonengine/worlds v0.1.2-0.20261223202816-952600266914
	golang.org/x/image v0.45.0
	golang.org/x/mod v0.38.0
	golang.org/x/sys v0.47.0
	modernc.org/sqlite v1.59.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/godbus/dbus/v5 v5.1.0 // indirect
	github.com/gogpu/gpucontext v0.32.3 // indirect
	github.com/gogpu/gputypes v0.9.3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jfreymuth/oggvorbis v1.0.6 // indirect
	github.com/klauspost/compress v1.20.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/mlange-42/ark v0.8.3 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/pion/dtls/v3 v3.1.9 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/transport/v5 v5.1.6 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/trogonengine/audio v0.1.1-0.20261221181543-feb5eafed152 // indirect
	github.com/trogonengine/audio3d v0.1.0 // indirect
	github.com/trogonengine/canvas v0.1.1 // indirect
	github.com/trogonengine/goffi v0.6.9-0.20261221175308-7685795abdbd // indirect
	github.com/trogonengine/gpu v0.1.1-0.20261223184117-47b38ca6b6dd // indirect
	github.com/trogonengine/platform v0.56.1-0.20261223202449-076615aba4f9 // indirect
	github.com/trogonengine/shader v0.22.9-0.20261221153513-71211c0b575c // indirect
	github.com/trogonengine/ui v0.0.0-20261221184452-d39a9c2061fd // indirect
	github.com/trogonengine/ui/style v0.0.0-20261221184452-d39a9c2061fd // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	golang.org/x/crypto v0.48.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	modernc.org/libc v1.75.7 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

tool (
	github.com/trogonengine/agents/cmd/mcp-bridge
	github.com/trogonengine/editor/cmd/editor
	github.com/trogonengine/editor/examples/minimal
)
