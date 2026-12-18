"""Run module suites on disposable, verified E02 sources with offline dependencies."""
import argparse
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile
import time

import integrate
import inventory
import modules

MODULES = (*integrate.DEPENDENCIES, "render", "editor-src", "trogon", "check")
LINT = "trogon/tools/lint"
# From trogonengine/gpu 169006460ea63ba2e81eda8169deaac39525053d.
# The module zip excludes the nested tools module. Use the byte-identical
# local copies only in the disposable layout check.
GPU_GOLDENS = {
    "api_rust.txt": "a0f15e1d4f48864b454de80c4cd37daaefece5fe0a2ff0ce423c4a4e8f90de5e",
    "api_wasm.txt": "4dbaf04a4ec9d95cac3050dabc6a4a6c4c2754eb2d3579f3d6bfc09fd2f413aa",
    "api_windows.txt": "8fa92ae0bfb41bc98c860d1737dabc5fa39cc98cb9b1f740b36702b9cd0a8df1",
}
GPU_DATA = Path("tools/apigolden/testdata")


def members(mode):
    if mode == "packaged":
        return (*modules.NAMES, LINT)
    return MODULES + ((LINT,) if mode == "standalone" else ())


def commands(mode, full):
    result = {}
    if mode in ("standalone", "packaged"):
        result.update(verify=["mod", "verify"], graph=["list", "-m", "all"],
                      tidy=["mod", "tidy", "-diff"])
    result["test"] = ["test", "-json", "-count=1", *([] if full else ["-short"]), "./..."]
    result["generate"] = ["generate", "./..."]
    return result


def events(path):
    summary = {"passed_count": 0, "failed": [], "skipped": [], "packages": {}}
    last = {}
    active = set()
    with path.open(errors="replace") as lines:
        for line in lines:
            try:
                e = json.loads(line)
            except ValueError:
                continue  # Go diagnostics on stderr
            if "Package" not in e:
                continue
            action, package, test = e["Action"], e["Package"], e.get("Test")
            key = package + "/" + (test or "")
            if action in ("start", "run"):
                active.add(key)
            if action == "output" and test and e["Output"].strip() and not e["Output"].startswith(("---", "===")):
                last[key] = e["Output"].strip()[:500]
            if action not in ("pass", "skip", "fail"):
                continue
            active.discard(key)
            if not test:
                summary["packages"][package] = {"status": action, "seconds": e.get("Elapsed")}
            elif action == "pass":
                summary["passed_count"] += 1
            elif action == "skip":
                summary["skipped"].append({"test": key, "reason": last.get(key)})
            if action == "fail":
                summary["failed"].append(key)
            last.pop(key, None)
    # A truncated stream can contain hundreds of passes before the
    # unfinished package or subtest. Do not promote those partial runs.
    summary["incomplete"] = sorted(active)
    return summary


def tests_passed(events):
    return (any(p["status"] == "pass" for p in events["packages"].values())
            and events["passed_count"] > 0 and not events["failed"] and not events["incomplete"])


def runner_hashes():
    paths = [Path(__file__), *(Path(m.__file__) for m in (integrate, inventory, modules))]
    return {p.name: modules.digest(p) for p in paths}


def execute(out, cwd, env, label, command):
    log = out / (label + ".log")
    print(label, flush=True)
    started = time.monotonic()
    with log.open("xb") as stream:
        result = subprocess.run(command, cwd=cwd, env=env, stdout=stream, stderr=subprocess.STDOUT)
    step = dict(name=label, command=command, sha256=modules.digest(log),
                seconds=round(time.monotonic() - started, 3),
                code=result.returncode, passed=result.returncode == 0)
    if "-json" in command:
        step.update(events(log))
        step["passed"] &= bool(step["packages"]) and not step["failed"] and step["passed_count"] > 0
    return step


def verify_gpu_references(root):
    data = root / "no-replace/gpu" / GPU_DATA
    for name, expected in GPU_GOLDENS.items():
        path = data / name
        modules.require(path.is_file() and modules.digest(path) == expected,
                        f"Missing or changed GPU API reference: {path}")


def gpu_environment(root, env):
    data = root / "gpu" / GPU_DATA
    data.mkdir(parents=True)
    for name in GPU_GOLDENS:
        shutil.copyfile(integrate.ROOT / "no-replace/gpu" / GPU_DATA / name, data / name)
    modules.require(modules.files(data) == GPU_GOLDENS, "GPU API references changed")
    # The inversion graph in --worktree mode runs git grep (tracked files only).
    # Index the entire disposable tree, including ignored and newly added Go
    # files. Keep the index outside the source checked for generation drift.
    fixture = dict(env, GIT_DIR=str(root.parent / "gpu.git"), GIT_WORK_TREE=str(root / "gpu"),
                   GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
    for key in ("GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR"):
        fixture.pop(key, None)
    for args in (["init", "-q"], ["add", "-f", "--", "."]):
        subprocess.run(["git", "-c", "core.hooksPath=/dev/null", *args],
                       cwd=root / "gpu", env=fixture, check=True)
    # A cached NVIDIA program can hide the first-link perspective regression.
    fixture["__GL_SHADER_DISK_CACHE"] = "0"
    return fixture


def run(source, out, mode, full, info):
    packaged = mode == "packaged"
    if packaged:
        modules.verify(source)
        signature = modules.digest(source/"source.json")
    else:
        signature = integrate.verify(source, info)
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOENV="off", GOFLAGS="-buildvcs=false", GOWORK="off",
               CGO_ENABLED="0", GOPROXY="off", GONOPROXY="none")
    report = dict(selection=signature, runners=runner_hashes(), mode=mode, full=full, machine=platform.platform(),
                  tags=[], started=time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                  environment={k: env.get(k) for k in ("GOFLAGS", "CGO_ENABLED", "GOPROXY", "DISPLAY",
                                                       "GOD3_GFX_BACKEND", "GOD3_GOLDEN_BACKENDS")},
                  groups=[], passed=False)
    def save():
        (out / "report.json").write_text(json.dumps(report, indent=2, sort_keys=True) + "\n")
    save()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp) / "work"
        if packaged:
            env, mirror = modules.toolchain()
            env = modules.isolated(env, Path(tmp)/"cache", source/"proxy", mirror)
            report["environment"].update(GOPROXY="private archives and offline module mirror",
                                         GOSUMDB="off", GOWORK="off", GOFLAGS=env["GOFLAGS"],
                                         GOD3_GFX_BACKEND=env["GOD3_GFX_BACKEND"])
            shutil.copytree(source/"modules", root)
            before = modules.files(root)
        else:
            for name in (*MODULES, "go.work", "go.work.sum", "selection.json"):
                if (source / name).is_dir():
                    shutil.copytree(source / name, root / name)
                else:
                    shutil.copy2(source / name, root / name)
            integrate.verify(root, info)
        if mode == "combined":
            env["GOWORK"] = str(root / "go.work")
        report["environment"]["GOWORK"] = "go.work" if mode == "combined" else "off"
        for module in members(mode):
            cwd = root / module
            module_env = gpu_environment(root, env) if module == "gpu" else env
            if module == LINT:
                # depcheck compares HEAD:go.mod to itself. Only the disposable
                # SDK copy gets a Git repository. No source checkout is staged.
                sdk = root / "trogon"
                for args in (["init", "-q"], ["add", "go.mod"], ["commit", "-qm", "test fixture"]):
                    subprocess.run(["git", "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid",
                                    "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", *args],
                                   cwd=sdk, env=env, check=True)
            group = dict(module=module, go=subprocess.check_output(["go", "version"], cwd=cwd,
                         env=env, text=True).strip(), steps=[])
            if module == "gpu":
                group["environment"] = {"__GL_SHADER_DISK_CACHE": module_env["__GL_SHADER_DISK_CACHE"]}
            report["groups"].append(group)
            for name, args in commands(mode, full).items():
                step = execute(out, cwd, module_env, module.replace("/", "-") + "-" + name, ["go", *args])
                group["steps"].append(step)
                save()
            try:
                if module == "gpu":
                    data = cwd / GPU_DATA
                    modules.require(modules.files(data) == GPU_GOLDENS, "GPU API references changed")
                    data.rename(root.parent / "checked-goldens")
                if packaged:
                    after = {p:d for p,d in modules.files(root).items() if not p.startswith("trogon/.git/")}
                    changed = [p for p in before.keys() | after.keys() if before.get(p) != after.get(p)]
                    modules.require(not changed, "changed files: "+", ".join(sorted(changed)))
                else:
                    integrate.verify(root, info)
            except ValueError as err:
                group["drift"] = str(err)
                save()
                # Never feed changed generated code to another module.
                return False
        report["passed"] = all(s["passed"] for g in report["groups"] for s in g["steps"])
        save()
        return report["passed"]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("standalone", "combined", "packaged"))
    parser.add_argument("out", type=Path)
    parser.add_argument("--full", action="store_true", help="include long and external-program tests")
    parser.add_argument("--source", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    raise SystemExit(0 if run(args.source.resolve(), args.out, args.mode, args.full, info) else 1)
