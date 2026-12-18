"""Export reviewed integrated workspace edits to a new directory and replay the patches."""
import argparse
from difflib import unified_diff
import json
from pathlib import Path
import tempfile

import integrate
import inventory


def delta(base, source, names):
    for member in names:
        files = set()
        for root in (base, source):
            files.update(p.relative_to(root) for p in (root / member).rglob("*") if p.is_file())
        for path in sorted(files):
            old, new = base / path, source / path
            a = old.read_bytes() if old.is_file() else b""
            b = new.read_bytes() if new.is_file() else b""
            if a == b:
                continue
            if any(data and (not data.endswith(b"\n") or b"\0" in data) for data in (a, b)):
                raise ValueError(f"cannot export non-text change: {path}")
            yield from unified_diff(a.decode().splitlines(True), b.decode().splitlines(True),
                                    "a/" + str(path) if old.is_file() else "/dev/null",
                                    "b/" + str(path) if new.is_file() else "/dev/null")


def export(source, out, info):
    expected = integrate.sources(source)
    out.mkdir(parents=True, exist_ok=False)
    patches = [out / p.name for p in integrate.PATCHES]
    with tempfile.TemporaryDirectory() as tmp:
        base = Path(tmp) / "base"
        data = integrate.stage(integrate.ROOT, base, info)
        integrate.combine(base, data, [])
        groups = [(*integrate.DEPENDENCIES, "render"), ("check", "trogon"), ("editor-src",)]
        for patch, names in zip(patches, groups, strict=True):
            with patch.open("x") as stream:
                stream.writelines(delta(base, source, names))
        replay = Path(tmp) / "replay"
        data = integrate.stage(integrate.ROOT, replay, info)
        integrate.combine(replay, data, patches)
        if expected != data["sources"] or expected != integrate.sources(source):
            raise ValueError("patch replay differs from source, check modes and empty files")
        for name in data["workspace"]:
            if (source / name).read_bytes() != (replay / name).read_bytes():
                raise ValueError(f"unexpected workspace change: {name}")
        signature = inventory.digest(data)
        (out / "selection.json").write_text(json.dumps(dict(data, sha256=signature), sort_keys=True, indent=2)+"\n")
        print("Replayed", signature)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--source", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    manifest = integrate.ROOT / "output/integration/E02/air.json"
    export(args.source.resolve(), args.out.resolve(), json.loads(manifest.read_text()))
