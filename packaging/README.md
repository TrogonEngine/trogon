# Linux SDK tools

Build `assetbake` and `scenefmt` from a clean SDK checkout on Linux amd64. Use [the pinned Go toolchain](../go.mod), Git, Bash and GNU coreutils.

```sh
store="$HOME/.local/share/trogon/tools"
id=$(bash packaging/sdk-tools.sh stage "$store") || exit 1
bash packaging/sdk-tools.sh verify "$store" "$id"
bash packaging/sdk-tools.sh use "$store" "$id"
```

Keep the checksum ID somewhere trusted. It detects corruption but cannot authenticate the publisher. Only `use` switches `current`. Pass an earlier ID to roll back.

Run `bash packaging/test-sdk-tools.sh` for an isolated build, rollback and corruption test.

Each bundle includes `versions.json` in its checksum. Run `bash packaging/plugins.sh matrix` for the same data from a checkout. See the [independent plugin release policy](../docs/versions.md) for update and rollback instructions.
