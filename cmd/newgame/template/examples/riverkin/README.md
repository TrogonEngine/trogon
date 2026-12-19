# Riverkin

A little river keeper wears a lantern on the tip of a curled hood. Stand
still to see it sway, walk with **W A S D** to watch it bounce, and tap
**Q** for a two-handed casting gesture. Riverkin changes the player’s
appearance and animation. It grants no spells.

Run these commands from the generated game's root directory.

```sh
go test ./cmd/riverkin
go run ./cmd/riverkin
go build -o mygame .
./mygame mods install examples/riverkin
./mygame mods verify
./mygame
```

On Windows, build `mygame.exe` and use `.\mygame.exe` in PowerShell.
Riverkin works on its own. If Runes is enabled too, Riverkin loads after
it so the mage wears this outfit and uses these motions.

## Make it your own

- Edit `records.json` to change the animation without rebuilding the pack.
  Try increasing the roll of `riverkin:idle.head.2` for a bigger head tilt.
  The idle and walk clips loop, so keep their first and last poses equal.
  The cast clip plays once.
- Edit `cmd/riverkin/mage.go` to reshape the robe, lantern or hood. The
  sleeves blend shoulder and elbow weights along the same rings of fabric.
  The hood bends between the head and tip joints.
- Edit `palette` in `cmd/riverkin/main.go` to change the nine materials.
  Rerun `go run ./cmd/riverkin` after changing the Go source. It writes
  `examples/riverkin/assets.pak`, which contains the mesh, materials and
  model with its skin binding.

The `riverkin:mage` appearance uses `mesh` for the geometry and `skin` for
the model. If you change the ten-joint skeleton, keep the joint names,
parents and rest offsets in the generator and `records.json` in sync.
Run the test again to check that the packed model binds to the rig.

Installation copies the example. Exit the game before updating the files
in `mods/riverkin`, then run `./mygame mods verify` and relaunch.
