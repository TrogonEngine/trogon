# Trogon live plugin integration

This branch packages the tested engine, Studio, SDK and Waterworks selection. Use Python 3.11+, Git, Bash 5.1+ and Go 1.27.1 on Linux. The preview uses procfs and util-linux for worker budgets. Studio needs a display and graphics driver.

```sh
git clone --depth 1 --branch workspace/pineford https://github.com/TrogonEngine/trogon.git
cd trogon/workspace
```

If you already have this checkout, start here from `trogon/workspace`. Leave `GOWORK` unset so Go can discover the exported workspace.

```sh
unset GOWORK
python3 -B checkout.py
```

## Headless MCP

From `trogon/workspace`, use `bash integrated/trogon/tools/agent-lite.sh` as an MCP server command. Add `1` to enable software thumbnails on demand at most once per second. The simulation advances independently. See the client configuration after checkout in `integrated/trogon/docs/agent-lite.md`. Run `python3 -B plano-trogon/agent_check.py` to exercise both launch modes. The original [Linux host measurements](output/integration/AgentLite/README.md) use a small test world.

## Pineford

After checkout, run `cd village`. Use `go run ./cmd/studio` to choose the campaign settings, then `go run . -project .` to play. The simulation options start off. For a headless MCP session with all four enabled and a map on request up to once per second, use `go run -tags nullbackend . -all -agent-fps 1`. Omit the FPS flag for text only. See [Pineford](village/README.md) for schedules, persistent items, letters, controls and Linux builds.

## Interactive preview

```sh
python3 -B plano-trogon/expedition.py
```

Press **F5** to play Pine Crossing. **Space** pauses the courier. Click a new destination, press **N** to generate a map or **R** to restart stopped workers. Edit the temporary files printed by the launcher to rebuild the forest and scout separately. Closing Studio discards those temporary files.

![Pine Crossing with two Go workers in Studio](output/integration/LiveRoutes/window/running.png)

## Reproduce the checks

`checkout.py` exports the 17 [pinned Git commits](modules.json) into a fresh `integrated/` directory. It verifies the bundled GPU API references before downloading any modules. It checks the engine and Waterworks source hashes before installing the directory. Running it again verifies the existing checkout and preserves local edits. The Go toolchain may need to download other dependencies on first use.

```sh
python3 -B -m unittest discover -s plano-trogon -p 'test_*.py'
python3 -B plano-trogon/agent_check.py
python3 -B plano-trogon/expedition_check.py /tmp/courier.json
cd integrated
CGO_ENABLED=0 go test ./check ./trogon/plugin/... ./trogon/examples/expedition/...
CGO_ENABLED=0 go run ./check -matrix
```

The previous [live routes report](output/integration/LiveRoutes/matrix.json) includes the optional Linux accessibility check. The [preview report](output/integration/LiveRoutes/limits.json) records replacement, crash recovery and independent budget changes. The [engineering plan](plano-trogon/PLANO.md) and [progress notes](plano-trogon/PROGRESS.md) cover a longer development history. Earlier local logs, build caches and packaged binaries are outside this checkout.

The original worktrees have [separate branch snapshots](work-branches.json). Their Go workspace files, example captures and checks are in [original](original). Use the pinned integration for combined testing. [Canopy Flight](https://github.com/TrogonEngine/canopy-flight/tree/dd336f33fe553bfd9f17ce1fb8df1699101efe04) uses the original local renderer and platform branches.

## Verify the standalone SDK and the exported modules

Run these commands from `trogon/workspace`. If you have a previous export, keep it in a separate directory. Checkout verifies existing files and refuses to overwrite local edits or mix selections.

```sh
reports=$(mktemp -d)
python3 -B plano-trogon/sdk_pins.py "$reports/pins"
python3 -B plano-trogon/sdk_pins.py "$reports/pins" --verify
```

The first command copies the standalone SDK into a temporary directory, sets `GOWORK=off` and starts with empty Go module and build caches. It needs access to the public Go modules. It checks every required version against the resolved graph and every Trogon version against the release matrix. Replacements, changed files and a second tidy that needs the network fail the check. The second command checks the recorded source and log hashes offline.

The module suites use the exported source and an already populated Go module cache. Run both variants even if one fails. The final command returns a nonzero status for stale, incomplete or failed evidence. Inspect each module’s test log for skipped platform and device tests.

```sh
python3 -B checkout.py
for mode in combined standalone; do
    python3 -B plano-trogon/validate.py "$mode" "$reports/$mode" || echo "$mode failed" >&2
done
python3 -B plano-trogon/evidence.py "$reports"
```

The GPU suite disables the NVIDIA OpenGL shader disk cache. This exercises first-time compilation even on machines that have rendered the test scene before. Check the GPU test log for skipped backends.

To retrace the original Platform edits without switching branches, use a full local Platform clone containing the [original snapshot](work-branches.json) and its history. The Go module cache must contain the original Platform dependency. The audit compares the snapshot parent, paths, modes and contents with the frozen inventory. It fails for missing, duplicate or unexplained changes.

```sh
python3 -B plano-trogon/disposition.py --platform-repo /path/to/platform \
    --platform-snapshot dc91ab0726e7254b1bab359df9faed1dde85add1 \
    --out "$reports/changes.json"
```
