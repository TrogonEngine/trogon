# Agent guards: the game/ import allowlist and guarded paths

1. The [Waterworks import test](https://github.com/TrogonEngine/waterworks/blob/main/arch_game_imports_test.go)
   rejects imports outside the allowlist in a `game/` package.
2. CI and the merge queue run [guardcheck](../tools/guardcheck) to reject agent commits that change
   `tools/`, CI configuration, lint allowlists or the architecture tests,
   unless the owner approves them.

Both assume agents are cooperative but make mistakes. **Neither is a security
boundary.** `os.StartProcess`, `go:linkname`, assembly, build scripts and test
code all get around an import list, and an agent can write any git identity
it likes. To run an agent you do not trust, put its whole engine instance in an
OS sandbox with no network and access to the project only.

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

The test file is a guarded path. To widen the allowlist, the owner has to
make the change or approve it.

## Guarded paths and the guard check

### Agent identity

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

Also end each commit message with an `Agent-Id: <id>` trailer. A commit
counts as an agent's when its **author or committer** email matches
`agent-*@*.invalid`, or when it has an `Agent-Id:` trailer. Every other
commit is the owner's. This also covers an owner's commit that an agent
rebased or cherry-picked: git sets the agent as committer, so the copy counts
as the agent's.

### The guard list

The [guard list](../tools/guardcheck/guarded-paths.txt) applies to every
repository that runs the check. It covers the following paths.

- `tools/`, `core/tools/` and `render/tools/`
- `.github/` and other CI configuration
- the lint allowlist and baseline files `licences.txt`, `bce.txt`,
  `benchgates.txt` and `allow.txt`, wherever they are
- `arch_test.go` and `arch_*_test.go` at any depth
- the list itself

The binary embeds the list, so a change to it takes effect only after the
owner merges it and the queue rebuilds the tool.

### The check

```sh
guardcheck [-C repo] base..head
```

guardcheck reads every commit in the range. When an agent commit adds,
changes, deletes or renames a guarded path, the check refuses it. The
exception is when a **later owner commit in the range** has a trailer that
names that commit or the path:

```text
Guarded-Approved-By: 3f2a9c1e      (the agent commit, at least 7 hex digits)
Guarded-Approved-By: tools/lint/   (a path or guard pattern)
```

Merge commits are checked only for what they change compared with every
parent (`git diff-tree --cc`). An agent that merges `main` into its branch
therefore does not pick up the owner's changes to `tools/`. Exit status: 0
when everything passes, 1 when a change is refused, 2 when the check cannot
run.

## Where it runs

### Check a pull request locally

From the root of a module with a sibling `trogon` clone, build the checker
from the SDK's current `origin/main`. Use a full clone so Git can inspect
the entire range, including merge commits.

```sh
git fetch origin main
git -C ../trogon fetch origin main
tmp=$(mktemp -d)
git -C ../trogon archive origin/main go.mod tools/guardcheck | tar -x -C "$tmp"
GOWORK=off CGO_ENABLED=0 go -C "$tmp/tools/guardcheck" build -buildvcs=false -o "$tmp/guardcheck" .
"$tmp/guardcheck" origin/main..HEAD
```

If a change needs approval, give the owner its commit hash and diff.
The owner can review just that change with `git show <hash>`. An approval
for one hash leaves later edits subject to the same review.

### In CI

The [SDK workflow](../.github/workflows/ci.yml) runs the `guard` job on public
pull requests and pushes to `main`. The [guard action](../.github/actions/guard/guard.sh)
builds guardcheck from trogon's `main` branch. It checks the commits a pull
request proposes (`base..head`) or a push adds (`before..after`). A refused
change fails the job until the owner approves it with a trailer or the agent
takes it back.

Waterworks runs the check in [its own CI](https://github.com/TrogonEngine/waterworks/blob/main/.github/workflows/ci.yml).
Other modules need a revision of the [reusable workflow](../.github/workflows/module.yml)
that includes the job. From the SDK root, run
`python3 -B -m unittest discover -s .github/actions/guard` to test the script.

### In a merge queue

Where agent work enters `main` without a hosted pull request, the merge
queue runs the same check under the owner's account, in a checkout outside
every agent worktree. Merges go one at a time:

1. Build guardcheck from the owner's `main` checkout of trogon, never from
   the branch under review:
   `go build -o "$QUEUE/guardcheck" ./tools/guardcheck`.
2. Fetch the agent's branch into the queue's checkout of each repository it
   changes, then run
   `"$QUEUE/guardcheck" -C <repo> main..<agent-branch>`.
3. On exit 1, stop: the branch does not merge. The owner reviews each refused
   change and either sends the branch back or approves it with an empty
   commit on the branch:
   `git commit --allow-empty -m "Approve guarded change" --trailer "Guarded-Approved-By: <commit or path>"`.
   Then run step 2 again.
4. On exit 0, run the rest of the queue: lints, the architecture tests, the
   scenarios. Then fast-forward `main`.
