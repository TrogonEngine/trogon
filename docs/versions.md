# Independent plugin versions

The SDK tests a set of exact pins in [go.mod](../go.mod). Mixer, Diagnostics, Effects and Text have independent SemVer tags. One plugin can ship a new build while the others stay on their current versions. The SDK's own [VERSION](../VERSION) names its release line. The Git tag identifies the published commit. Later changes on main never modify that tag.

```sh
bash packaging/plugins.sh matrix
bash packaging/plugins.sh check
```

The JSON matrix includes the SDK version, Go toolchain, Trogon module pins and fork replacements. The tool bundle carries the same matrix alongside its Git build information. In a game, run `GOWORK=off go list -m all` to see the actual module graph. Copy the appropriate [fork replacements](modules.md#fork-dependencies) into the game's main module.

## Update policy

[Update plugin versions](../.github/workflows/plugins.yml) checks the four plugins daily at 06:23 UTC. Run it manually with **Apply** off to preview a change. It can take time for a new tag to appear on the Go proxy.

| Current pin | Eligible automatic changes |
| --- | --- |
| `v0.1.0-alpha.1` | Later alphas for 0.1.0 or the final 0.1.0 release |
| `v0.3.2` | Later stable patches in 0.3 |
| `v1.2.3` | Later stable minor or patch releases within v1 |

The resolver skips pseudo-versions, downgrades, excluded versions, other prerelease channels and new major versions. The Go module path must match the major version. New requirements, indirect upgrades, toolchain changes and fork changes need a separate review. Plugins cannot replace the SDK's pins. A failed check leaves main unchanged.

The read-only job tests the complete candidate, cross-builds and packages the SDK. A separate job resolves the versions again on the original SDK commit. It accepts only the same patch to `go.mod` and `go.sum`, and pushes only while main is still at that base. It never changes a game checkout, releases a new SDK or deploys Waterworks.

To inspect a proposed update locally, start with a clean checkout.

```sh
bash packaging/plugins.sh update
git diff -- go.mod go.sum
GOWORK=off bash tools/check.sh -short
```

## Release and rollback

1. Choose the next version in the module that changed. Update its VERSION, run the standalone suite and wait for its main CI. For the SDK, also run `bash packaging/test-plugins.sh` and `bash packaging/test-sdk-tools.sh`.
2. Tag the tested commit with that exact version. The SDK also tags its nested lint module at the same commit as `tools/lint/vX.Y.Z` so standalone example checks can resolve the matching tools. Plugin tags are independent of that pair.
3. Verify the published version from a separate consumer with `GOWORK=off`. For example, run `go get github.com/trogonengine/mixer@v0.1.0-alpha.1` in a test game and check its resulting module graph.
4. To undo an SDK update, revert the pin change, add a Go `exclude` for the bad version, tidy and run the suite. Publish a fresh version for any correction. Keep existing tags immutable.

Module versions do not change saved games or scene, prefab and journal formats. The pre-1.0 [format rules](../AGENTS.md) still apply.
