# Trogon live plugin integration

This branch packages the tested engine, Studio, SDK and Waterworks selection. Use Python 3.11+, Git and Go 1.27 on Linux. The preview uses procfs and util-linux for worker budgets. Studio needs a display and graphics driver.

```sh
git clone --depth 1 --branch workspace/live-routes https://github.com/TrogonEngine/trogon.git
cd trogon/workspace
python3 -B checkout.py
python3 -B plano-trogon/expedition.py
```

Press **F5** to play Pine Crossing. **Space** pauses the courier. Click a new destination, press **N** to generate a map or **R** to restart stopped workers. Edit the temporary files printed by the launcher to rebuild the forest and scout separately. Closing Studio discards those temporary files.

![Pine Crossing with two Go workers in Studio](output/integration/LiveRoutes/window/running.png)

## Reproduce the checks

`checkout.py` exports the 16 [pinned Git commits](modules.json) into a fresh `integrated/` directory. It checks the engine and Waterworks source hashes before installing the directory. Running it again verifies the existing checkout and preserves local edits. The Go toolchain may need to download other dependencies on first use.

```sh
python3 -B plano-trogon/expedition_check.py /tmp/courier.json
cd integrated
CGO_ENABLED=0 go test ./check ./trogon/plugin/... ./trogon/examples/expedition/...
CGO_ENABLED=0 go run ./check -matrix
```

The [integration report](output/integration/LiveRoutes/matrix.json) includes the optional Linux accessibility check. The [preview report](output/integration/LiveRoutes/limits.json) records replacement, crash recovery and independent budget changes. The [engineering plan](plano-trogon/PLANO.md) and [progress notes](plano-trogon/PROGRESS.md) cover a longer development history. Earlier local logs, build caches and packaged binaries are outside this checkout.

The original worktrees have [separate branch snapshots](work-branches.json). Their Go workspace files, example captures and checks are in [original](original). Use the pinned integration for combined testing. [Canopy Flight](https://github.com/TrogonEngine/canopy-flight/tree/dd336f33fe553bfd9f17ce1fb8df1699101efe04) uses the original local renderer and platform branches.
