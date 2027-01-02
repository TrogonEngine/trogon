# Working on Trogon

## Find the code

Check `git status --short --branch` and review existing changes before editing. Start with the subsystem's `README.md` for its packages and `GUIDE.md` for a working example. The [folder guide](docs/guides/conventions.md) covers all 27 subsystems and the [dependency guide](docs/guides/modules.md#folder-boundaries) explains which imports are allowed.

| Work | Start here |
| --- | --- |
| Runtime, lifecycle and diagnostics | [foundation/](foundation/) |
| Assets, mods and plugins | [content/](content/) |
| Physics, navigation and AI | [simulation/](simulation/) |
| Characters, animation and pose graphs | [actors/](actors/) |
| Procedural generation and worlds | [environment/](environment/) |
| Renderer, 3D scenes and effects | [graphics/](graphics/) |
| UI, text and motion | [presentation/](presentation/) |
| Mixing, spatial audio and device drivers | [audio/](audio/) |
| Netcode and Steam | [network/](network/) |
| Studio and agent integrations | [tools/editor/](tools/editor/) and [tools/agents/](tools/agents/) |
| Playtests, headless runs and Go test helpers | [testing/](testing/) |

Keep tests beside their package and fixtures in its `testdata/`. Put reusable logic in the subsystem that owns it. Keep standalone commands in `cmd/` and demos in `examples/`. Studio and the MCP bridge use their own `cmd/` directories for access to internal packages.

When moving a package, update imports, examples, templates, scripts, CI and documentation together. Check the boundaries in [internal/arch](internal/arch/) and the package lists in [tools/check.sh](tools/check.sh). Verify game consumers against the changed SDK.

## Before 1.0

Change formats in place. These rules also apply when a blueprint or checklist requests support for older formats.

- Keep `schema_version` at 1 for scenes, prefabs, journals and locks. Rewrite the checked-in data in the new format.
- Do not add migrations, archived old-format fixtures, readers for older forms or compatibility shims.
- Re-record affected replays and regenerate invalidated goldens. Review the resulting changes.
- Mark requests for migrations or old-version support as inapplicable before 1.0.

## Verify changes

Run commands from the SDK root with the toolchain selected for this checkout. Check `go version` and `go env GOWORK` first. For an isolated check of the SDK's pinned dependencies, use the environment below in a subshell. Replace the example packages with the changed packages and their callers.

```sh
(
  export GOWORK=off CGO_ENABLED=0
  go test -short ./internal/arch ./tools/agents/...
  go test -short -tags agentapi ./tools/agents/...
)
```

For Studio, run `bash tools/check.sh -short test-editor`. To check that a project loads without opening a window, run the following command.

```sh
go run ./tools/editor/cmd/studio -project tools/editor/examples/minimal -config-report
```

Run `bash tools/check.sh -short static` for cross-cutting changes. It runs `go generate ./...`, so inspect the working tree before and after. The nested modules in `tools/lint` and `tools/author` have separate dependencies. Run `GOWORK=off go -C tools/lint test ./...` or the corresponding command for `tools/author` when editing them.
