# Independent plugin versions

The SDK tests a set of exact pins in [go.mod](../go.mod). Every Trogon module has independent SemVer tags: the Mixer, Diagnostics, Effects and Text plugins, and Agents, Animation, Assets, Core, Editor, Navigation, Physics, Playtest and Render. One plugin can ship a new build while the others stay on their current versions. The SDK's own [VERSION](../VERSION) names its release line. The Git tag identifies the published commit. Later changes on main never modify that tag.

```sh
bash packaging/plugins.sh matrix
bash packaging/plugins.sh check
```

The JSON matrix lists the SDK version, Go toolchain and Trogon module pins. The tool bundle carries the same matrix alongside its Git build information, and its `toolcheck` verifies that every tool was built from those pins (see [Linux SDK tools](../packaging/README.md#provenance)). In a game, run `GOWORK=off go list -m all` to see the actual module graph. Import [forks](modules.md#fork-dependencies) by their `github.com/trogonengine/...` paths. Go resolves them through ordinary requirements.

## Update policy

[Update plugin versions](../.github/workflows/plugins.yml) checks the four plugins and the SDK's other release pins daily at 06:23 UTC. A module pinned to a pseudo-version stays put until someone pins a release. Run it manually with **Apply** off to preview a change. Scheduled runs and manual runs with **Apply** on can open a dependency PR. It can take time for a new tag to appear on the Go proxy.

| Current pin | Eligible automatic changes |
| --- | --- |
| `v0.1.0-alpha.1` | Later alphas for 0.1.0 or the final 0.1.0 release |
| `v0.3.2` | Later stable patches in 0.3 |
| `v1.2.3` | Later stable minor or patch releases within v1 |

The resolver skips pseudo-versions, downgrades, excluded versions, other prerelease channels and new major versions. The Go module path must match the major version. New requirements, indirect upgrades, toolchain changes and fork changes need a separate review. Plugins cannot replace the SDK's pins. A failed check leaves main unchanged.

The updater tries all eligible releases together first. This lets related modules move together. If the resulting dependency graph violates the pin policy, breaks the build or fails the SDK architecture test, the updater tries each proposed pin in module path order. Each successful trial becomes the starting point for the next. Look for `Selected` and `Deferred` in the log. For example, a Core update that breaks the pinned Physics interface can wait while Navigation advances.

A failed download, dependency resolution error or checksum failure stops the run. No files change when every candidate is deferred. The next run retries deferred modules. A group that needs to move together can still require a separate PR if another conflict blocks the full batch.

The read-only job tests the final selection, cross-builds and packages the SDK. A separate job resolves the versions again on the original SDK commit. It accepts only the same patch to `go.mod` and `go.sum`, and opens or refreshes the `deps/plugin-versions` PR only while main is still at that base. Merging that PR runs CI on main, which then opens the release PR. Game checkouts and Waterworks stay untouched.

To inspect a proposed update locally, start with a clean checkout.

```sh
bash packaging/plugins.sh update
git diff -- go.mod go.sum
GOWORK=off bash tools/check.sh -short
```

### Verify an update on the consumers

Before publishing an SDK update, check it on Waterworks and the Playtest lamps example. `tools/sdkverify` copies each consumer's `origin/main` with `git archive` and never writes to a checkout. With the workspace off, it builds and replays the reference routes three times: on the original pins, with the candidate's pins and forks, and after restoring the original `go.mod` and `go.sum`. The Waterworks route is its scenario suite and the lamps route is its scenarios. It reports the resolved module graph, the pins and the forks in effect against the candidate. A route result is the exit status and the SHA-256 of standard output.

```sh
go run ./tools/sdkverify -from v0.1.0-alpha.11:go.mod -to v0.1.0-alpha.12:go.mod
go run ./tools/sdkverify -to go.mod -version v0.1.0-alpha.12 -json
```

Without `-from`, it applies every pin and fork of the candidate. With `-from`, it applies only the changes. When comparing older manifests that use `replace`, the verifier reports a fork as `missing` if the consumer uses the upstream module and `wrong` if it uses a different replacement. The tool exits 1 when a consumer does not build, an intended fork is missing or wrong, the update changes a route result, or the revert does not restore the baseline. Checkouts default to `../waterworks` and `../playtest` beside the SDK. Use `-waterworks`, `-playtest` and `-ref` to override them.

## Automatic releases

Each repository releases independently. A green main CI runs the [release action](../.github/actions/release) in a fresh checkout. The plugins pin that action to an SDK commit. Pull request builds and tag builds cannot publish. This follows [Release Drafter](https://github.com/release-drafter/release-drafter)'s PR categories and version rules, with a tracked changelog and a Git transaction for Go tags.

The action matches merged PRs against first-parent commits since the previous tag. Use a clear PR title. Add labels or use a conventional title to choose the section. A plain PR title still appears under Changed. Use `skip-changelog` or `skip-release` to omit an internal PR. Direct pushes qualify only with `feat:`, `fix:`, `perf:`, `revert:`, `deps:` or `chore(deps):` prefixes. Scopes and a breaking `!` are supported. An empty selection leaves the version alone.

| Change | Label examples | Stable release |
| --- | --- | --- |
| Breaking changes | `breaking`, `semver:major` | Minor for v0. From v1, stop for Go module path review. |
| Added | `feature`, `enhancement`, `semver:minor` | Minor |
| Fixed, Performance, Dependencies or Changed | `bug`, `performance`, `dependencies`, `semver:patch` | Patch |

The highest impact wins. During alpha, beta or rc, only the numeric suffix advances. For example, Mixer can go from `v0.1.0-alpha.1` to `v0.1.0-alpha.2` while Text stays on alpha.1. Promotion to another channel or stable requires an explicit release decision. Keep VERSION, the first changelog entry and the matching tags together for manual promotions.

Changes reach `main` through pull requests. After tests pass, the bot updates
`VERSION` and `CHANGELOG.md` on `release/next` and opens or refreshes a
`chore(release): vX.Y.Z` PR. Later merges to `main` refresh that PR.
The release PR itself never appears in a changelog.

Merging a release PR publishes the release. The next green run on `main`
tags the merge commit and pushes the tags atomically. The SDK includes
`tools/lint/vX.Y.Z` in the same push. A stale run yields to the newer build.
The bot publishes the same notes to GitHub Releases and marks previews
as prereleases.

### Check a release PR before merging

Check the proposed version and changelog from the repository root. The diff
should contain only `CHANGELOG.md` and `VERSION`.

```sh
git fetch origin main release/next
git diff origin/main...origin/release/next
gh pr view release/next --json headRefOid,url
gh run list --workflow ci.yml --branch release/next --event pull_request --limit 1 \
  --json headSha,status,conclusion,url
```

If the PR shows no checks, compare the run's `headSha` with the PR's
`headRefOid`. A bot-created run can be waiting for approval
(`action_required`). Check its source branch, workflow and diff before
approving the run in GitHub Actions. Then watch the PR checks.

```sh
gh pr checks release/next --watch
```

A manual `gh workflow run ci.yml --ref release/next` tests the branch
separately. It leaves a pending PR run waiting for approval. If another
merge refreshes the release PR, verify the new head again. The publish
job requires `main` and stays skipped on `release/next`.

### Preview and recovery

From a clean, full SDK clone with GitHub CLI authenticated, preview without writing anything.

```sh
GITHUB_REPOSITORY=TrogonEngine/trogon python3 -I .github/actions/release/release.py
python3 -B -m unittest discover -s .github/actions/release
```

For a plugin, run the same script by absolute path from the plugin checkout and set GITHUB_REPOSITORY to its name, for example `TrogonEngine/text`.

If GitHub Releases was unavailable after the push, dispatch **CI** on current main. It repairs the missing release from the changelog before processing new changes. Verify the resulting tag from a clean consumer with `GOWORK=off go mod download -json github.com/trogonengine/mixer@v0.1.0-alpha.1`, substituting your module and version.

To undo a bad SDK update, revert the pin change, add a Go `exclude` for that version, tidy and run the suite. Publish a fresh correction and keep existing tags immutable.

Module versions do not change saved games or scene, prefab and journal formats. The pre-1.0 [format rules](../AGENTS.md) still apply.
