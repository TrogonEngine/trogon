# Forks of dependencies

The blueprint keeps a fork-ready mirror of the `gogpu` libraries and carries
fixes in it until upstream releases them ([§1](../../docs/blueprint/01-vision-scope-constraints.md),
dependency policy, items 3 and 4). This folder holds what each fork carries
and how it is kept current.

## `github.com/gogpu/wgpu` → `github.com/cssbruno/wgpu`

| Patch | Fixes | Evidence |
|---|---|---|
| `wgpu/patches/0001-metal-delete-block-pointer-entries.patch` | The Metal backend never deletes its block-address-to-ID entries when a command buffer's completion callbacks fire, so every submit leaks a few map entries (1.3 → 26 MB of live heap in 30 minutes on the Intel Mac runner). | [S0 runner results](../../docs/reviews/2026-12-09-s0-github-runners.md); soak with and without the patch on both Macs |

The fork keeps upstream's module path, so god3 uses it with a `replace`
directive:

    replace github.com/gogpu/wgpu => github.com/cssbruno/wgpu v0.35.6-god3.1

**Status:** the fork does not exist yet. Creating it is the owner's step
(Fork on GitHub, public, so `go` can download it without a token). Then:

1. Create a branch `god3` at upstream's `v0.35.6` tag and commit each patch on
   it, one commit per patch, with the message from the table above.
2. Tag `v0.35.6-god3.1` on the `god3` branch and push.
3. Add the `replace` line to god3's `go.mod`.

## How it stays current

By hand; the repository runs no hosted CI (removed 2026-12-09 for cost).

- **Is a patch still needed?** Run `patchstatus.sh` on each patch against
  upstream's newest release. It prints NEEDED, UPSTREAM (drop it) or
  CONFLICT (rework it).
- **Moving to a new upstream release:** in the fork, rebase the `god3`
  commits onto the new tag with `git rebase --empty=drop`, so commits
  upstream already made are dropped. Tag the result `<release>-god3.1`,
  then move god3's `replace` line to it in a reviewed change.
