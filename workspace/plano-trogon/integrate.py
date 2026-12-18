"""Stage and test a clean, relocatable local integration workspace."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess

import inventory

ROOT = Path(__file__).resolve().parents[1]
MEMBERS = {"m11-m12/editor": "editor-src", "m11-m12/render": "render",
           "m13-m16/trogon": "trogon", "m13-m16/check": "check"}
DEPENDENCIES = ("core", "animation", "assets", "diagnostics", "navigation", "physics",
                "playtest", "procedural", "worlds", "gpu", "platform", "text", "agents")
PATCHES = [Path(__file__).with_name(n) for n in ("engine.patch", "sdk.patch", "studio.patch")]


def verify_graph(graph, info):
    target = info["workspaces"]["m13-m16"]["workspace"]
    expected = {}
    for name, node in target["modules"].items():
        expected[name] = dict(node, local=MEMBERS[node["local"]]) if "local" in node else node
    if graph["modules"] != expected or graph["edges"] != target["edges"] or graph["toolchain"] != target["toolchain"]:
        raise ValueError("staging changed the resolved module graph")


def sources(out):
    return {d: inventory.module_files(out, Path(d), set())["source_sha256"]
            for d in (*MEMBERS.values(), *DEPENDENCIES) if (out / d).is_dir()}


def verify(out, info):
    """Reject stale records, without running Go against the working files."""
    inventory.compare(info, info)
    data = json.loads((out / "selection.json").read_text())
    signature = data.pop("sha256")
    if signature != inventory.digest(data) or data["inventory"] != info["sha256"]:
        raise ValueError("selection and inventory do not match")
    if "patches" in data:
        if data["patches"] != {p.name: inventory.describe(p, "source")["sha256"] for p in PATCHES}:
            raise ValueError("integration patch changed")
    current = sources(out)
    if current != data["sources"]:
        names = sorted(n for n in current.keys() | data["sources"].keys()
                       if current.get(n) != data["sources"].get(n))
        raise ValueError(f"changed or missing modules: {names}")
    for name in ("go.work", "go.work.sum"):
        if inventory.describe(out / name, "workspace")["sha256"] != data["workspace"][name]:
            raise ValueError(f"workspace input changed: {name}")
    return signature


def apply_delta(out, patch):
    if patch.name == "studio.patch":
        # The Studio patch includes literal binary diffs for sample images.
        subprocess.run(["git", "apply", "--no-index", "--whitespace=nowarn",
                        str(patch.resolve())], cwd=out, check=True)
        return
    subprocess.run(["patch", "--batch", "--forward", "--fuzz=0", "-s", "-p1", "-i",
                    str(patch.resolve())], cwd=out, check=True)


def combine(out, data, patches=None):
    """Promote selected dependency sources to local modules before applying the delta."""
    expected = dict(data["graph"]["modules"])
    bases = {}
    for name in DEPENDENCIES:
        module = "github.com/trogonengine/" + name
        version = expected[module]["version"]
        # The editor selects a higher physics revision than the standalone SDK.
        # Render selects a newer GPU fork than the standalone SDK.
        consumer = out / {"physics": "editor-src", "gpu": "render"}.get(name, "trogon")
        cached = json.loads(inventory.run(consumer, "go", "mod", "download", "-json",
                                          module + "@" + version))
        pin = f'{module} {version} {cached["Sum"]}'
        if pin not in (consumer / "go.sum").read_text().splitlines():
            raise ValueError(f"missing consumer checksum for {module}")
        dest = out / name
        shutil.copytree(cached["Dir"], dest)
        # Only change permissions in the new copy. Never modify the Go cache.
        for path in [dest, *dest.rglob("*")]:
            path.chmod(path.stat().st_mode | 0o200)
        bases[name] = {"version": version, "sum": cached["Sum"],
                       "source_sha256": inventory.module_files(out, Path(name), set())["source_sha256"]}
        expected[module] = dict(expected[module], version=None, local=name)
    work = out / "go.work"
    inventory.run(out, "go", "work", "use", *("./" + n for n in DEPENDENCIES), work=work)
    if patches is None:
        patches = PATCHES
    for patch in patches:
        apply_delta(out, patch)
    graph = inventory.resolve(out, ".", True)
    if not patches:
        # The original Agents pin reaches Game UI through its older renderer.
        # Only refresh.py builds this unpatched input for computing the delta.
        expected["github.com/trogonengine/gameui"] = {"version": "v0.1.0-alpha.1", "go": "1.27"}
    else:
        # The aligned render dependency declares Go 1.27.0.
        expected["github.com/trogonengine/agents"]["go"] = "1.27.0"
        # The SDK pins the UI and its nested style module at one revision.
        for name in ("github.com/trogonengine/ui", "github.com/trogonengine/ui/style"):
            expected[name] = dict(expected[name], version="v0.0.0-20261217074126-28d173433c3e")
    if graph["modules"] != expected:
        drift = [k for k in expected.keys() | graph["modules"].keys()
                 if expected.get(k) != graph["modules"].get(k)]
        raise ValueError(f"unexpected combined dependencies: {drift}")
    data.update(graph=graph, sources=sources(out), bases=bases,
                patches={p.name: inventory.describe(p, "source")["sha256"] for p in patches})
    data["workspace"] = {p: inventory.describe(out / p, "workspace")["sha256"]
                         for p in ("go.work", "go.work.sum")}


def stage(root, out, info):
    inventory.compare(info, info)
    if any(out.is_relative_to(root / d) for d in info["modules"]):
        raise ValueError("destination inside source module")
    out.mkdir(parents=True, exist_ok=False)
    for src, dst in MEMBERS.items():
        item = info["modules"][src]
        inventory.copy_inputs(root / src, out / dst,
                              {"modules": {".": item}, "workspaces": {}}, False)
    work = info["workspaces"]["m13-m16"]
    version = work["workspace"]["toolchain"].removeprefix("go")
    use = "".join(f"\t./{name}\n" for name in sorted(MEMBERS.values()))
    (out / "go.work").write_text(f"go {version}\n\nuse (\n{use})\n")
    sums = root / "m13-m16/go.work.sum"
    if inventory.describe(sums, "workspace") != work["files"]["go.work.sum"]:
        raise ValueError("workspace checksums changed")
    shutil.copy(sums, out / "go.work.sum")
    graph = inventory.resolve(out, ".", True)
    verify_graph(graph, info)
    expected = {dst: info["modules"][src]["source_sha256"] for src, dst in MEMBERS.items()}
    if sources(out) != expected:
        raise ValueError("staged sources differ from inventory")
    return {"inventory": info["sha256"], "graph": graph, "sources": expected,
            "workspace": {p: inventory.describe(out / p, "workspace")["sha256"]
                          for p in ("go.work", "go.work.sum")}}


def test(out, data):
    env = dict(os.environ, CGO_ENABLED="0", GOPROXY="off", GONOPROXY="none", GOENV="off",
               GOWORK=str(out / "go.work"), GOFLAGS="-buildvcs=false")
    def go(*args, **kwargs):
        subprocess.run(["go", *args], cwd=out, env=env, check=True, **kwargs)
    go("test", "-count=1", "./check")
    go("build", "./editor-src/...", "./render/...", "./trogon/...")
    if "core" in data["sources"]:
        go("test", "-count=1", "./core", "./core/contracts/gfx", "./animation/...", "./assets",
           "./assets/bake/...", "./diagnostics/...", "./navigation/...", "./physics/...",
           "./playtest/...", "./procedural/...", "./worlds/...", "./render/...", "./editor-src/map2d",
           "./editor-src/layout", "./editor-src/studio", "./trogon/examples/...",
           "./trogon/internal/assetcheck", "./trogon/tools/assetcheck", "./trogon/cmd/assetbake")
    report = out / "check.json"
    with report.open("x") as stream:
        go("run", "./check", stdout=stream)
    checks = json.loads(report.read_text())
    if not checks["Passed"] or not checks["Results"] or any(not r["Passed"] for r in checks["Results"]):
        raise ValueError("combined gate failed")
    if sources(out) != data["sources"] or any(inventory.describe(out / p, "workspace")["sha256"] != sha
                                               for p, sha in data["workspace"].items()):
        raise ValueError("build or tests modified workspace inputs")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--manifest", type=Path, default=ROOT / "output/integration/E02/air.json")
    parser.add_argument("--baseline", action="store_true", help="use the four original workspace members")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--test", action="store_true")
    mode.add_argument("--verify", action="store_true", help="validate an existing staged workspace without writes")
    args = parser.parse_args()
    try:
        out = args.out.resolve()
        info = json.loads(args.manifest.read_text())
        if args.verify:
            print("Verified", verify(out, info))
            return
        data = stage(ROOT, out, info)
        if not args.baseline:
            combine(out, data)
        signature = inventory.digest(data)
        (out / "selection.json").write_text(json.dumps({"sha256": signature, **data}, sort_keys=True, indent=2) + "\n")
        print("Staged", signature, flush=True)
        if args.test:
            test(out, data)
    except (ValueError, OSError, KeyError, subprocess.CalledProcessError) as err:
        parser.error(str(err))


if __name__ == "__main__":
    main()
