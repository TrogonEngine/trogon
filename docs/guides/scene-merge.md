# Merging scenes in git

Scene and prefab files are JSON, and git's line merge does not know what an entity is. Two branches that edit different entities of one `.scene` often touch neighbouring lines, and git then writes `<<<<<<<` markers into the file, which no longer parses. `scenefmt -merge` is a git merge driver that merges the three versions by entity and field instead, with the structural merge library the editor's conflict view uses (blueprint §7, "Structural Merge").

## What the driver does

Git runs `scenefmt -merge %O %A %B -path %P` for each `.scene` or `.prefab` file that both sides changed:

- **No conflict** (different entities, different fields of one entity, the same value on both sides): the merged file is written in canonical form, so it passes `scenefmt -check`. The driver exits 0 and git takes the file as merged.
- **Conflict** (the same field set to different values, delete against edit, an object deleted on one side and given a new child on the other, reparents that form a cycle, the same UUID added twice, a newer `schema_version`): the file is left as ours, which is valid JSON and has no conflict markers. Each conflict goes to stderr as `<path>: conflict <JSON pointer>: <reason> (base …, ours …, theirs …)`. The editor's conflict file `<path>.conflict.json` is written next to the scene, and the driver exits 1, so git reports the path as unmerged.
- **Not a scene** (a file that does not parse, or already holds conflict markers): nothing is merged. Ours stays and the driver exits 1.

A scene does not list the objects inside its prefab instances, and the driver reads only the three versions of the file. When one side deletes an instance and the other hangs an object from a member of an instance, the driver may not know whether it is the same instance. It then reports `delete versus edit` on the deleted instance rather than guess; the object stays where the other side put it.

With no common ancestor (both branches added the file), the base counts as an empty scene. Rebase, cherry-pick and revert use the same driver.

## Install

1. Install a `scenefmt` that knows the project's component types. A game uses its own command, which wraps the engine's formatter with its types. For The Waterworks:

   ```sh
   cd waterworks && go install ./cmd/scenefmt
   ```

   A project with only engine components can use `go install github.com/trogonengine/trogon/cmd/scenefmt@latest`.

2. Name the driver in the repository's `.gitattributes`, committed so that every clone uses it:

   ```gitattributes
   # Structural merge of scenes and prefabs (docs/guides/scene-merge.md in trogon).
   *.scene  merge=trogon-scene
   *.prefab merge=trogon-scene
   ```

3. Define the driver in each clone. Git never takes merge-driver commands from the repository, so every clone needs this once:

   ```sh
   git config merge.trogon-scene.name "Trogon structural scene merge"
   git config merge.trogon-scene.driver "$(go env GOPATH)/bin/scenefmt -merge %O %A %B -path %P"
   ```

   Use the absolute path of the binary from step 1 if `GOBIN` is set. Git runs the driver from the top of the work tree, so `%P` and the conflict file are relative to it.

4. Optionally, keep conflict files out of commits:

   ```gitignore
   *.conflict.json
   ```

If `.gitattributes` names `trogon-scene` but the clone lacks the `git config` lines, git falls back to its line merge without a warning. `scenefmt -check-driver [dir]` detects this: it exits 1 with the command to install the driver, 0 when the setup is complete or no attribute names the driver, and 2 outside a git work tree. Run it from a pre-commit hook or a project check script. Rebases use the same driver, so a rebase of a branch over another that edits other entities of the scene replays cleanly.

## Resolving a conflict

After `git merge` reports a conflict on a scene, the file holds ours:

- Open the scene in the editor. It reads `<path>.conflict.json` (it matches the file by its path from the project root, so the project root must be the repository root), shows each conflicting field with its base, ours and theirs values, writes the chosen result and moves the conflict file aside. Then `git add <path>`.
- Without the editor, take one side whole with `git checkout --ours <path>` or `git checkout --theirs <path>`, or edit the JSON by hand. Then run `scenefmt -check <path>`, delete `<path>.conflict.json`, and `git add <path>`.

A conflict file that no longer counts does not come in the way. The next merge of the same scene removes it. After `git merge --abort`, or once the merge is committed, the editor moves it aside at the next save.

The conflict file can only be written when ours is canonical, as checked-in scenes are. Otherwise the driver says so on stderr and still exits 1.
