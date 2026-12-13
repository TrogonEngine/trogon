# Linux SDK tools

Trogon ships as Go modules. This local packaging check covers two developer commands, `assetbake` and `scenefmt`. Applications choose their own deployment process. Waterworks remains a source example.

Run `bash packaging/test-sdk-tools.sh` in a clean SDK checkout on Linux amd64 using the Go toolchain from `go.mod`, Git, Bash and GNU coreutils. CI runs the same test in temporary directories. It checks independent builds, selection of two different revisions, rollback and rejection of corrupted files. It uploads nothing and creates no releases.

For a local tool directory outside the checkout, run these commands from the SDK root.

```sh
store="$HOME/.local/share/trogon/tools"
id=$(bash packaging/sdk-tools.sh stage "$store") || exit 1
bash packaging/sdk-tools.sh verify "$store" "$id"
bash packaging/sdk-tools.sh use "$store" "$id"
```

Staging produces the two executables, their Go build metadata and a checksum list. Keep the printed ID, the SHA-256 of that list, in a trusted location. The ID detects damage but does not authenticate the publisher. Only `use` switches the local `current` link. Reuse an earlier ID to switch back. The test never modifies your installed tools.
