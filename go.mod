module github.com/trogonengine/trogon

go 1.27.0

toolchain go1.27.1

require (
	github.com/fsnotify/fsnotify v1.10.1
	github.com/go-gl/mathgl v1.2.0
	github.com/go-text/typesetting v0.3.5
	github.com/godbus/dbus/v5 v5.1.0
	github.com/gogpu/gpucontext v0.32.3
	github.com/gogpu/gputypes v0.9.3
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/klauspost/compress v1.20.0
	github.com/lib/pq v1.10.9
	github.com/mlange-42/ark v0.8.3
	github.com/pion/stun/v4 v4.0.1
	github.com/pion/turn/v5 v5.1.4
	github.com/qmuntal/gltf v0.29.0
	github.com/trogonengine/audio v0.2.0-native.1
	github.com/trogonengine/canvas v0.1.2-0.20261224125631-afc80b66bdf4
	github.com/trogonengine/gpu v0.2.0-native.1
	github.com/trogonengine/platform v0.57.0-native.1
	github.com/trogonengine/shader v0.22.9-0.20261224184219-0667a3184d7b
	github.com/trogonengine/ui v0.0.0-20261224181037-f2d3c7070044
	github.com/trogonengine/ui/style v0.0.0-20261224003109-4bb281aba238
	golang.org/x/image v0.45.0
	golang.org/x/mod v0.38.0
	golang.org/x/sys v0.47.0
	golang.org/x/text v0.41.0
	modernc.org/sqlite v1.59.0
)

require (
	github.com/coregx/signals v0.1.1 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/pion/dtls/v3 v3.1.9 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/transport/v5 v5.1.6 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	golang.org/x/crypto v0.48.0 // indirect
	modernc.org/libc v1.75.7 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

tool (
	github.com/trogonengine/trogon/agents/cmd/mcp-bridge
	github.com/trogonengine/trogon/editor/cmd/studio
	github.com/trogonengine/trogon/editor/examples/minimal
)

exclude github.com/go-webgpu/goffi v0.6.9

exclude (
	github.com/trogonengine/goffi v0.6.9-0.20261215015804-0008ff855f52
	github.com/trogonengine/goffi v0.6.9-0.20261216030932-c763cf27edd2
)
