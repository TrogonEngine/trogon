# Dunes

Wind carries sand over long, curving ridges and down their steep slip faces. Watch a gust travel along a crest as the low sun shines through gaps in the sandstone.

Run from the local Trogon workspace root with Go 1.27.1 and Vulkan available.

```sh
CGO_ENABLED=0 go run ./trogon/examples/dunes -glide
```

| Key | Action |
| --- | --- |
| C | Start the camera glide or hold the current view |
| Left and right arrows | Orbit the camera |
| Up and down arrows | Raise or lower the camera |
| Space | Pause or resume the scene and camera glide |
| W | Toggle storm winds |
| G | Toggle god rays |
| P | Toggle grains and dust |
| R | Restore the starting view, wind and effects |
| Escape | Close the demo |

The camera takes eight seconds to approach the nearest ridge and eight more to return. Omit `-glide` to start at the overlook with the camera still. The arrow keys also work while paused. The camera stays above the moving surface.

Use `-storm` to start with strong gusts, `-no-sand` to hide airborne sand or `-no-rays` to disable the light shafts. Use `-width 640` for a smaller window. With `-demo`, the player exits after eight seconds of simulation.

## Capture

The window and offscreen renderer share the same simulation. Choose a new directory for each capture. Existing PNGs are protected from overwrites.

```sh
go run ./trogon/examples/dunes -out output/dunes-stills
go run ./trogon/examples/dunes -glide -out output/dunes-frames -width 1280 -frames 240 -fps 30
```

The first command renders the opening view and two more stills three seconds apart. The second captures the eight-second approach at 30 fps, the default sequence rate. To encode those frames with FFmpeg, run

```sh
ffmpeg -n -framerate 30 -i output/dunes-frames/dunes-%04d.png -c:v libx264 -crf 15 -pix_fmt yuv420p -movflags +faststart output/dunes-preview.mp4
```

## How it works

- [Terrain](terrain.go) combines a fixed bed with four rows of migrating ridges. A bend travels along each crest as the wind pushes it forward. The deformation stream updates surface positions, normals and shadows. The accelerated motion is procedural. The demo does not simulate erosion or conserve sediment.
- [Sand shading](sand.wgsl) blends two sets of moving ripples on windward slopes. The steeper, sheltered faces are smoother. A separate texture keeps individual grains visible near the camera.
- [Wind](wind.go) drives 3,600 bouncing grains and 720 fine dust streaks. Two moving gust fronts affect how high grains lift and how densely dust gathers. Particles move at 60 Hz and collide with the changing terrain. A fixed seed makes a reset repeatable.
- [Lighting](scene.go) uses shadowed volumetric fog and a drifting cloud layer. Pause with Space and press G to see how the [sandstone formations](canyon.go) and dune crests shape the beams.

Run `go test ./trogon/examples/dunes` to check crest curvature, slope asymmetry, surface continuity, normals, grains, camera clearance, reset and controls. Run `GOD3_GFX_BACKEND=vulkan go test -count=1 -v ./trogon/examples/dunes` to compare offscreen frames and isolate the effects of light shafts, airborne sand, ripple motion, mesh deformation and camera travel.
