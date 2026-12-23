"""Create and apply offline file patches between verified desktop game ZIPs."""
import argparse
import json
import os
from pathlib import Path
import tempfile
import zipfile

import desktop


def digest(path):
    with path.open("rb") as source:
        return desktop.copy_digest(source)


def changes(before, after):
    if any(before[key] != after.get(key) for key in ("name", "package", "target", "profile")):
        raise ValueError("patch requires matching game, package, target and profile")
    exe = desktop.executable(before["name"], before["target"])
    old, new = before.get("assets", {}), after.get("assets", {})
    if not isinstance(new, dict) or len(new) > desktop.MAX_ASSETS:
        raise ValueError("invalid patch assets")
    desktop.asset_names(new)
    changed = [name for name in sorted(new) if name not in old or old[name] != new[name]]
    if before["sha256"] != after["sha256"]:
        changed.insert(0, exe)
    return exe, changed, sorted(old.keys() - new.keys())


def copy_member(source, dest, name, exe):
    info = desktop.entry(name, 0o100755 if name == exe else 0o100644)
    info.file_size = source.getinfo(name).file_size
    with source.open(name) as reader, dest.open(info, "w") as writer:
        desktop.copy_digest(reader, writer)


def create(base, target, output):
    before, after = desktop.verify(base), desktop.verify(target)
    exe, changed, removed = changes(before, after)
    manifest = {"base_sha256": digest(base), "target_sha256": digest(target), "removed": removed}
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        candidate = Path(tmp) / "patch.zip"
        with zipfile.ZipFile(target) as src, zipfile.ZipFile(candidate, "x") as dest:
            dest.writestr(desktop.entry("patch.json"), json.dumps(manifest, sort_keys=True))
            for name in [*changed, "build.json"]:
                copy_member(src, dest, name, exe)
        # A valid ZIP can use different compression settings or timestamps.
        # Only publish if this patch reproduces the original bytes.
        apply(base, candidate, Path(tmp) / "check.zip")
        os.link(candidate, output)


def read_manifest(archive, name):
    if archive.getinfo(name).file_size > desktop.MAX_MANIFEST_BYTES:
        raise ValueError("oversized patch manifest")
    manifest = json.loads(archive.read(name))
    if not isinstance(manifest, dict):
        raise ValueError("invalid patch manifest")
    return manifest


def apply(base, update, output):
    before = desktop.verify(base)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        candidate = Path(tmp) / "game.zip"
        with zipfile.ZipFile(base) as original, zipfile.ZipFile(update) as delta:
            names = delta.namelist()
            if not 2 <= len(names) <= desktop.MAX_ASSETS + 3 or names[0] != "patch.json" or names[-1] != "build.json":
                raise ValueError("unexpected patch layout")
            manifest = read_manifest(delta, "patch.json")
            if manifest.get("base_sha256") != digest(base):
                raise ValueError("wrong base archive")
            after = read_manifest(delta, "build.json")
            exe, changed, removed = changes(before, after)
            if names != ["patch.json", *changed, "build.json"] or manifest.get("removed") != removed:
                raise ValueError("unexpected patch entries or removals")
            if any(i.orig_filename != i.filename or i.external_attr >> 16 !=
                   (0o100755 if i.filename == exe else 0o100644) for i in delta.infolist()):
                raise ValueError("unexpected patch name or permissions")
            # Select only entries from the validated target layout. No patch
            # path is ever extracted to the filesystem or used to delete a file.
            assets = sorted(after.get("assets", {}))
            supplied = set(names[1:])
            sources = {n: delta if n in supplied else original for n in [exe, *assets, "build.json"]}
            if (sources[exe].getinfo(exe).file_size > desktop.MAX_EXE_BYTES or
                    sum(sources[n].getinfo(n).file_size for n in assets) > desktop.MAX_ASSET_BYTES):
                raise ValueError("oversized patched archive")
            with zipfile.ZipFile(candidate, "x") as dest:
                for name, source in sources.items():
                    copy_member(source, dest, name, exe)
        if digest(candidate) != manifest.get("target_sha256"):
            raise ValueError("target archive checksum mismatch")
        desktop.verify(candidate)
        os.link(candidate, output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for operation, argument in [(create, "target"), (apply, "update")]:
        command = commands.add_parser(operation.__name__)
        command.add_argument("base", type=Path)
        command.add_argument("source", metavar=argument, type=Path)
        command.add_argument("output", type=Path)
        command.set_defaults(operation=operation)
    args = parser.parse_args()
    args.operation(args.base, args.source, args.output)
    print(digest(args.output), args.output)
