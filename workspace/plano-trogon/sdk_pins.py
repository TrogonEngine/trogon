"""Check the standalone SDK pins in a disposable checkout with an empty module cache."""
import argparse
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tempfile
import time

import inventory
import modules

STEPS = {
    "toolchain": ["go", "version"],
    "requirements": ["go", "mod", "edit", "-json"],
    "download": ["go", "mod", "download"],
    "matrix": ["bash", "packaging/plugins.sh", "matrix"],
    "tidy": ["go", "mod", "tidy", "-diff"],
    "graph": ["go", "list", "-mod=readonly", "-m", "all"],
    "verify": ["go", "mod", "verify"],
    "tidy-offline": ["go", "mod", "tidy", "-diff"],
}
ENV = {"GOWORK": "off", "GOENV": "off", "GOFLAGS": "-buildvcs=false -modcacherw",
       "CGO_ENABLED": "0", "GOTOOLCHAIN": "local"}
SDK = modules.ORG + "trogon"


def snapshot(sdk):
    # The packaged workspace is an independent module. Its nested export can
    # change while we are working and must never supply a standalone dependency.
    files = {}
    for child in sorted(sdk.iterdir()):
        if child.name in (".git", ".engine", "workspace"):
            continue
        for path in [child, *child.rglob("*")]:
            if path.is_symlink():
                raise ValueError(f"unexpected SDK symlink: {path}")
            if path.is_file():
                files[path.relative_to(sdk).as_posix()] = modules.digest(path)
    modules.require("go.mod" in files and "go.sum" in files, "missing SDK module files")
    return inventory.digest(files)


def requirements(data):
    modules.require(data["Module"]["Path"] == SDK, "requirements: wrong SDK")
    modules.require(not data.get("Replace"), "requirements: SDK replacements are forbidden")
    return {m["Path"]: m["Version"] for m in data["Require"]}


def compare(sdk, data, matrix, graph):
    direct = requirements(data)
    selected = {}
    rows = graph.splitlines()
    modules.require(rows and rows[0] == SDK, "graph: wrong main module")
    for line in rows[1:]:
        parts = line.split()
        modules.require(len(parts) == 2 and parts[0] not in selected,
                        f"graph: unexpected module or replacement: {line}")
        selected[parts[0]] = parts[1]
    for name, version in direct.items():
        modules.require(selected.get(name) == version,
                        f"graph: {name} expected {version}, got {selected.get(name)}")
    pins = {m["path"]: m["version"] for m in matrix["modules"]}
    actual = {k: v for k, v in selected.items() if k.startswith(modules.ORG)}
    modules.require(len(pins) == len(matrix["modules"]) and pins == actual and pins,
                    f"matrix: missing, duplicate or different pins: {sorted(set(pins.items()) ^ set(actual.items()))}")
    modules.require(matrix["sdk"] == (sdk / "VERSION").read_text().strip()
                    and matrix["go"] == data["Go"] and matrix["toolchain"] == data["Toolchain"],
                    "matrix: SDK or Go version mismatch")
    return {"selected": len(selected), "required": len(direct), "trogon": len(pins)}


def inspect(sdk, out, record):
    modules.require(record["source"] == snapshot(sdk), "stale SDK source")
    modules.require(record["runner"] == modules.digest(Path(__file__)), "stale pin checker")
    modules.require(record["environment"] == ENV, "wrong validation environment")
    steps = record["steps"]
    modules.require([s["name"] for s in steps] == list(STEPS),
                    f"expected {list(STEPS)}, got {[s['name'] for s in steps]}")
    for step in steps:
        name = step["name"]
        modules.require(step["command"] == STEPS[name] and step["exit"] == 0,
                        f"{name}: wrong command or failed execution")
        for ext in ("stdout", "stderr"):
            path = out / f"{name}.{ext}"
            modules.require(path.is_file() and modules.digest(path) == step[ext], f"{name}: stale {ext}")
    def output(name):
        return (out / f"{name}.stdout").read_text()
    modules.require(output("verify").strip() == "all modules verified", "verify: no verification result")
    for name in ("tidy", "tidy-offline"):
        modules.require(not output(name).strip(), f"{name}: module files need changes")
    modules.require(record["after"] == record["source"], "SDK files changed during validation")
    return compare(sdk, json.loads(output("requirements")), json.loads(output("matrix")), output("graph"))


def run(sdk, out):
    modules.require(not out.is_relative_to(sdk), "place reports outside the SDK tree")
    out.mkdir(parents=True, exist_ok=False)
    record = dict(source=snapshot(sdk), runner=modules.digest(Path(__file__)), machine=platform.platform(),
                  environment=ENV, steps=[], passed=False)
    def save():
        modules.dump(out / "report.json", record)
    save()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        src = root / "sdk"
        shutil.copytree(sdk, src, ignore=lambda d, _: (".git", ".engine", "workspace") if Path(d) == sdk else ())
        modules.require(record["source"] == snapshot(src), "incomplete SDK copy")
        # Resolve the SDK's Go binary before isolating the caches. In particular
        # plugins.sh uses GOTOOLCHAIN=local and must see that same binary.
        env = dict(os.environ, GOWORK="off", GOENV="off", GOFLAGS="")
        goroot = subprocess.check_output(["go", "env", "GOROOT"], env=env, cwd=src, text=True).strip()
        env.update(ENV, GOROOT=goroot, PATH=str(Path(goroot)/"bin")+os.pathsep+env["PATH"],
                   GOMODCACHE=str(root/"mod"), GOCACHE=str(root/"build"), GOPATH=str(root/"path"))
        for name, command in STEPS.items():
            print(name, flush=True)
            if name == "tidy-offline":
                env.update(GOPROXY="off", GONOPROXY="none", GOVCS="*:off")
            started = time.monotonic()
            stdout, stderr = out / f"{name}.stdout", out / f"{name}.stderr"
            with stdout.open("xb") as log, stderr.open("xb") as errors:
                proc = subprocess.run(command, cwd=src, env=env, stdout=log, stderr=errors, timeout=900)
            record["steps"].append(dict(name=name, command=command, exit=proc.returncode,
                                        seconds=round(time.monotonic()-started, 3),
                                        stdout=modules.digest(stdout), stderr=modules.digest(stderr)))
            save()
            modules.require(proc.returncode == 0, f"{name} failed, see {stdout} and {stderr}")
            if name == "requirements":
                requirements(json.loads(stdout.read_text()))
        record["after"] = snapshot(src)
        save()
    record["counts"] = inspect(sdk, out, record)
    record["passed"] = True
    save()


def verify(sdk, out):
    record = json.loads((out/"report.json").read_text())
    counts = inspect(sdk, out, record)
    modules.require(record["passed"] is True and record["counts"] == counts, "invalid pin report summary")
    return counts


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path, help="fresh report directory outside the SDK")
    parser.add_argument("--sdk", type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument("--verify", action="store_true", help="audit the saved logs without running Go")
    args = parser.parse_args()
    sdk, out = args.sdk.resolve(), args.out.resolve()
    try:
        if not args.verify:
            run(sdk, out)
        print(json.dumps(verify(sdk, out)))
    except (OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as exc:
        sys.exit(f"SDK pins: {exc}")
