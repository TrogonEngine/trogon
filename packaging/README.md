# Linux SDK tools

Build `assetbake` and `scenefmt` from a clean SDK checkout on Linux amd64. Use [the pinned Go toolchain](../go.mod), Git, Bash and GNU coreutils.

```sh
store="$HOME/.local/share/trogon/tools"
id=$(bash packaging/sdk-tools.sh stage "$store") || exit 1
bash packaging/sdk-tools.sh verify "$store" "$id"
bash packaging/sdk-tools.sh use "$store" "$id"
```

Keep the checksum ID somewhere trusted. It detects corruption but cannot authenticate the publisher. Only `use` and `rollback` switch `current`. Pass an earlier ID to `use`, or run `rollback` to return to the bundle that was active before. Each switch remembers the old bundle as `previous`, so a second `rollback` switches back.

Run `bash packaging/test-sdk-tools.sh` for an isolated build, provenance, rollback and corruption test. Its restore phase runs under `unshare -rn` without network access when user namespaces are available.

## Provenance

Each bundle carries `toolcheck`, which reads the Go build information embedded in the three executables without running them. It requires one clean Git revision of this module, the matrix's Go toolchain, a static linux/amd64 build with cgo off and `-trimpath`, and the pinned versions and fork replacements from `versions.json`. `build-info.txt` must match the embedded data exactly. `verify` checks the checksums first and only then runs the bundle's own `toolcheck`. Pass `-revision` to require a specific commit.

```sh
"$store/$id/toolcheck" -revision "$(git rev-parse v0.1.0-alpha.12^{commit})" "$store/$id"
```

Each bundle includes `versions.json` in its checksum. Run `bash packaging/plugins.sh matrix` for the same data from a checkout. See the [independent plugin release policy](../docs/versions.md) for update and rollback instructions.

## Another machine

`export` writes a reproducible tar archive of a verified bundle. `import` accepts only the bundle's own file names, verifies the extracted copy against the ID and only then adds it to the store. Neither command needs Go, Git or the network.

```sh
bash packaging/sdk-tools.sh export "$store" "$id" "trogon-tools-$id.tar"
bash packaging/sdk-tools.sh import "$other_store" "trogon-tools-$id.tar" "$id"
```

`bash packaging/clean-machine.sh [IMAGE]` repeats this in a fresh Podman container (default `debian:stable-slim`) with no Go toolchain, running as `nobody` with `--network=none`. It carries the bundles for HEAD and a later commit, verifies provenance, runs both tools on SDK test data, rolls back and forward, and refuses a corrupted archive and a corrupted previous bundle. CI does not run it.
