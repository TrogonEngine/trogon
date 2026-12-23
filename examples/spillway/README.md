# Spillway

A timber gate holds back a reservoir. A ram strikes the gate, the wall breaks into twenty buoyant pieces, and the flood bends the reeds and puts out the brazier. A moving storm feeds both pools.

## Play

Use Go 1.27.1 and the local Trogon workspace with the accompanying changes to render and physics. The GPU smoke solver requires a desktop compute backend. Run these commands from the workspace root.

```sh
CGO_ENABLED=0 go run ./trogon/examples/spillway
```

| Control | Action |
| --- | --- |
| Space | Launch the ram once |
| Left and right arrows | Orbit around the channel |
| Y | Advance the season by a quarter year |
| Escape | Close the window |

Use `-demo` to play a three-second simulation and exit automatically. Use `-width 640 -rays=false` to reduce rendering work. The water still uses a planar reflection. Set `-year .8` to start in winter. A year begins in spring and wraps at one.

## Capture and reload

The capture path uses Vulkan by default. Set `GOD3_GFX_BACKEND` to select a desktop backend. Pick a fresh output directory. The example refuses to overwrite files.

```sh
go run ./trogon/examples/spillway -out output/spillway
go run ./trogon/examples/spillway -load output/spillway/spillway.json -out output/spillway
go run ./trogon/examples/spillway -load output/spillway/spillway.json
```

The first run writes `01-gate.png`, `02-breach.png`, `03-flood.png` and `spillway.json`. The second writes `restored.png` in a new process. The third continues the simulation in a window. Stills use the same camera and three settled samples per shot. The camera cut between shots discards stale history.

The checkpoint contains the simulation tick, water columns, closed faces, debris geometry and motion, reed spring state and the extinguished flag. The scene regenerates the terrain, lights and root positions from constants and fixed seeds. Camera angle, season, solver contact caches, smoke voxels and temporal rendering history are transient. Reuse the same `-year` to compare the plants.

## How the systems interact

- [Simulation](simulation.go) advances a physics world at 60 Hz. Only a qualifying contact with the gate opens the middle nineteen faces of the barrier. The water grid supplies buoyancy and drag to each shard. Debris sweeps and water current bend the reeds.
- [Geometry](geometry.go) builds the scene in Go. The channel bed combines two material sets, displaces the vertices and uses parallax occlusion for fine relief. The lamps illuminate the polished metal and are eligible for reservoir sampling in ray-traced reflections.
- [Drawing](scene.go) updates the GPU smoke field at 30 Hz. Once the water reaches the brazier, emission stops and existing smoke dissipates. The downstream average water level sets a single planar reflection height. The simulated surface, foam and refracted irradiance follow the grid.
- [Capture](main.go) and the [window player](window.go) share the same simulation and rendering code.

The water solver uses a closed, two-dimensional height field. A gate blocks its faces at every depth. The debris responds to water forces and does not displace the simulated water. The gate hardware is decorative. The wooden slab supplies the fracture geometry.

Run `go test ./trogon/examples/spillway` for the fixed-tick impact, flooding and reload checks. Run `GOD3_GFX_BACKEND=vulkan go test -count=1 -v ./trogon/examples/spillway` to compare the captured frames with a fresh render of the checkpoint. Neither test opens a window.
