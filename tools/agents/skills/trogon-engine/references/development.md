# Working on the engine

Use `SDK` and `GO` from the entrypoint. In the multi-repo tree set `ROOT` to the parent of `SDK`. Inspect `git -C "$SDK" status -sb` and diffs in the affected paths. Preserve concurrent changes. Run from the actual module or use absolute paths with `-C`.

## Boundaries and evidence

- The engine is one module. Internal imports include `github.com/trogonengine/trogon/`. UI and style live in `presentation/ui` and `presentation/ui/style`. GPU and the other forks have their own module paths. Verify them in `go.mod` and `docs/guides/modules.md` before introducing a replacement.
- Check `internal/arch/folders_test.go` for permitted dependencies, including tests and tagged files. Use `foundation/core/contracts` where packages share an interface. Keep SDK root composition out of lower-level engine packages.
- Follow this checkout's pre-1.0 rules in `AGENTS.md`. Scene, prefab, journal and lock formats stay at `schema_version` 1. Update checked-in data alongside format changes. Re-record intentionally invalidated replays and goldens after checking the behavioral change. Avoid compatibility readers and migrations.
- Run the changed package and its consumers. For example, `"$GO" -C "$SDK" test -count=1 -short ./foundation/core/... ./internal/arch`. For bridge changes also test `./tools/agents/...` with and without `-tags agentapi`. Select the matching groups in `tools/check.sh` for wider checks. The script invokes `go` from PATH, and `static` runs generation. Review local edits before generation.
- Run Go commands used by child tools with the intended compiler. In this workspace a subshell with `PATH="$ROOT/forks/trogon-go/trogon:$PATH"` puts the wrapper first. Set `TROGON_GO="$GO"` for Studio game builds where supported. Use the launch command printed by `dev-build` for the full set of tags and flags.

## Studio, Harbor and the shared fork

Run from `ROOT`. For a local development package, use `./forks/trogon-go/trogon/dev-build`. Set `TROGON_TARGET=studio`, `harbor` or `mcp-bridge` to isolate a target. Each invocation creates a fresh directory. Preserve existing `output/` results. Keep Harbor's `assets/harbor.stage.json` with the executable. Run `./forks/trogon-go/trogon/harbor -check-stage` for a windowless stage check. The separate `trogon/studio` launcher inside the fork builds a pinned engine revision.

The Go compiler and runtime for both applications live in the one `forks/trogon-go` checkout on branch `trogon`. Check its branch, status and other agents' diffs before edits. Read `forks/trogon-go/trogon/README.md` for rebuilds, code generation and focused compiler/runtime tests. Use `./forks/trogon-go/trogon/go`, which sets GOROOT, disables cgo and defaults GOEXPERIMENT to simd. Compare compiler revisions with separate caches when their version strings coincide. Measure the actual workload with the same scene, settings and flags. Treat `trogonruntime` as instrumentation and remeasure without it for production numbers.
