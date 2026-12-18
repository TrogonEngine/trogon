"""Build a relocatable consumer workspace next to the verified engine modules."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess
import tempfile

import integrate
import inventory
import refresh

PATCH = Path(__file__).with_suffix(".patch")
CLUSTERS = PATCH.parent / "goldens/m3-clusters.png"
ROOT = integrate.ROOT
INFO = json.loads((ROOT / "output/integration/E02/air.json").read_text())
SOURCE = INFO["modules"]["waterworks"]


def baseline(dest):
    inventory.copy_inputs(ROOT, dest, {"modules": {"waterworks": SOURCE}, "workspaces": {}}, False)
    # Binary references travel alongside the text patch. Both export and
    # replay start with exactly these bytes, before applying reviews.json.
    shutil.copyfile(CLUSTERS, dest / "waterworks/testdata/golden" / CLUSTERS.name)


def check_reference(dest):
    directory = dest / "waterworks/testdata/golden"
    reviews = json.loads((directory / "reviews.json").read_text())
    digest = sha(CLUSTERS)
    if reviews["images"][CLUSTERS.name] != digest or sha(directory / CLUSTERS.name) != digest:
        raise ValueError("Waterworks cluster reference differs from the recorded review")
    return digest


def sha(path):
    return inventory.describe(path, "source")["sha256"]


def signature(root):
    return inventory.module_files(root, Path("consumers/waterworks"), set())["source_sha256"]


def stage(root):
    engine = integrate.verify(root, INFO)
    # Keep the original module pins and the main workspace byte-for-byte.
    # Run from consumers/waterworks so Go selects this separate go.work.
    dest = root / "consumers"
    dest.mkdir(exist_ok=False)
    baseline(dest)
    subprocess.run(["patch", "-s", "--batch", "--forward", "--fuzz=0", "-p1", "-i", PATCH.resolve()],
                   cwd=dest, check=True)
    work = dest / "go.work"
    work.write_text((root / "go.work").read_text().replace("\t./", "\t../"))
    shutil.copyfile(root / "go.work.sum", dest / "go.work.sum")
    inventory.run(dest, "go", "work", "use", "./waterworks", work=work)
    graph = inventory.resolve(root, "consumers", True)
    members = {node["local"] for node in graph["modules"].values() if "local" in node}
    if members != set(integrate.sources(root)) | {"consumers/waterworks"}:
        raise ValueError(f"unexpected local modules: {members}")
    data = dict(engine=engine, source=SOURCE["source_sha256"], revision=SOURCE["head"],
                patch=sha(PATCH), clusters=check_reference(dest), waterworks=signature(root), graph=graph,
                workspace={p: sha(dest / p) for p in ("go.work", "go.work.sum")})
    (dest / "selection.json").write_text(json.dumps(dict(data, sha256=inventory.digest(data)),
                                                    sort_keys=True, indent=2) + "\n")
    return verify(root)


def verify(root):
    dest = root / "consumers"
    data = json.loads((dest / "selection.json").read_text())
    digest = data.pop("sha256")
    if (inventory.digest(data) != digest or data["engine"] != integrate.verify(root, INFO)
            or data["source"] != SOURCE["source_sha256"] or data["revision"] != SOURCE["head"]
            or data["clusters"] != check_reference(dest) or data["patch"] != sha(PATCH) or data["waterworks"] != signature(root)
            or data["workspace"] != {p: sha(dest / p) for p in ("go.work", "go.work.sum")}):
        raise ValueError("consumer inputs or engine selection changed")
    return digest


def export(root, out):
    # Rebuild from the recorded working tree including both local editor edits.
    with tempfile.TemporaryDirectory() as tmp:
        base = Path(tmp)
        check_reference(root / "consumers")
        baseline(base)
        with out.open("x") as stream:
            stream.writelines(refresh.delta(base, root / "consumers", ["waterworks"]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("engine", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--verify", action="store_true")
    mode.add_argument("--export", type=Path)
    args = parser.parse_args()
    root = args.engine.resolve()
    if args.export:
        export(root, args.export)
    else:
        print(verify(root) if args.verify else stage(root))
