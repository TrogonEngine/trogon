# Agents: the game/ import allowlist and commit identity

The [Waterworks import test](https://github.com/TrogonEngine/waterworks/blob/main/arch_game_imports_test.go)
rejects imports outside the allowlist in a `game/` package.

It assumes agents are cooperative but make mistakes. **It is not a security
boundary.** `os.StartProcess`, `go:linkname`, assembly, build scripts and test
code all get around an import list. To run an agent you do not trust, put its
whole engine instance in an OS sandbox with no network and access to the
project only.

## The game/ import allowlist

Run the architecture tests from the parent of the Waterworks checkout.

```sh
GOWORK=off CGO_ENABLED=0 go -C waterworks test -run '^TestGameImport' .
```

It parses every Go file under `game/`, including test files and files behind
build tags, and allows each import only if it is one of these:

- **A standard-library package** that is not on `gameDeniedStdlib`. The
  denied ones are `os/exec`, `net` and its subpackages, `crypto/tls`,
  `log/syslog`, `unsafe`, `syscall` (and `syscall/js`), `plugin`,
  `runtime/cgo`, `runtime/debug`, `reflect`, `debug/*` and `"C"`.
- **A package of the waterworks module.**
- **A package of a module on `gameModules`.** That is `github.com/go-gl/mathgl`
  and the engine modules `core`, `animation`, `physics`, `navigation` and
  `assets`. `editor`, `mixer` and `text` are allowed in `_test.go` files only,
  because game code reaches plugins through the contracts.
- **An entry of `gameImportExceptions`**, which names one file and one import
  and gives the reason. Today there are two, both in tests:
  - `game/components/components_test.go` imports `os/exec` to run
    `go list -m` for the schema-lock check.
  - `game/autopilot/scenario_test.go` imports `reflect` for
    `reflect.DeepEqual`.

The lists were taken from what `game/` imports today, so the lint passes on
the current tree. An exception with no reason, or one that no longer matches
an import, fails the test. `TestGameImportRulesCatchViolations` shows that
each kind of disallowed import is reported. It also parses a gameplay file
that imports `net` and `os/exec`.

`os` stays allowed because settings and the bake tools read and write files.
This leaves a gap: `os.StartProcess` can still start a process.

## Agent identity

Every agent commits with its own identity. Set it in a shell dedicated to the
agent so the owner's other worktrees keep their usual Git settings. Replace
`7` with the agent's ID.

```sh
agent_id=7
export GIT_AUTHOR_EMAIL="agent-${agent_id}@waterworks.invalid"
export GIT_AUTHOR_NAME="agent ${agent_id}"
export GIT_COMMITTER_EMAIL="$GIT_AUTHOR_EMAIL"
export GIT_COMMITTER_NAME="$GIT_AUTHOR_NAME"
```

Also end each commit message with an `Agent-Id: <id>` trailer.
