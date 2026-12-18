"""Launch a disposable copy of the Go preview example from the integrated workspace."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

import integrate


DEFAULT_BUDGETS = (64, 32)
DEFAULT_VM = (2048, 2048)


def budget_source(teal, amber, teal_vm=2048, amber_vm=2048):
    for name, resident, ceiling in (("Teal", teal, teal_vm), ("Amber", amber, amber_vm)):
        if type(ceiling) is not int or not 1 <= ceiling < 1 << 43:
            raise ValueError(f"{name} needs a positive, finite virtual memory ceiling in MiB")
        if type(resident) is not int or not 1 <= resident <= ceiling:
            raise ValueError(f"{name} resident budget must be whole MiB from 1 to {ceiling}")
    return (f"package main\n\nconst tealMiB = {teal}\nconst amberMiB = {amber}\n"
            f"const tealVirtualMiB = {teal_vm}\nconst amberVirtualMiB = {amber_vm}\n")


def add_plugins(game, budgets=DEFAULT_BUDGETS, ceilings=DEFAULT_VM):
    limits = budget_source(*budgets, *ceilings)
    path = game / "main.go"
    source = path.read_text()
    call = "if err := preview.Run(core.NewApp(bird), bird.paint); err != nil {"
    if source.count(call) != 1 or any((game / f).exists() for f in ("plugins.go", "budgets.go")):
        raise ValueError("unexpected live demo layout")
    path.write_text(source.replace(call, "app, draw, workers := withPlugins(bird)\n\tif err := preview.Run(app, draw, workers...); err != nil {"))
    shutil.copyfile(Path(__file__).parent / "probes/live/plugins.go", game / "plugins.go")
    (game / "budgets.go").write_text(limits)


def prepare(root, tmp, env, plugins=False, budgets=DEFAULT_BUDGETS, ceilings=DEFAULT_VM, *, game_source=None):
    binary = tmp / ("editor.exe" if os.name == "nt" else "editor")
    project = tmp / "project"
    game = tmp / "game"
    shutil.copytree(root / "editor-src/examples/minimal", project)
    shutil.copytree(game_source or root / "editor-src/examples/live", game)
    if plugins:
        add_plugins(game, budgets, ceilings)
    (game / "go.mod").write_text("module preview.test/demo\n\ngo 1.27.0\n")
    env.update(GOWORK=str(root / "go.work"), CGO_ENABLED="0")
    subprocess.run(["go", "build", "-buildvcs=false", "-o", binary, "./editor-src/cmd/editor"],
                   cwd=root, env=env, check=True)
    modules = subprocess.check_output(["go", "list", "-m", "-f", "{{.Dir}}"], cwd=root / "editor-src",
                                      env=env, text=True)
    work = game / "go.work"
    work.write_text("go 1.27.0\nuse .\n" + "".join(f'use {json.dumps(d)}\n' for d in modules.splitlines()))
    env.update(GOWORK=str(work))
    if plugins:
        # Keep the worker sources outside the game watcher. Changes to either
        # package must not launch a replacement preview.
        (game/"companions.go").write_text("package main\n\nconst companionDir = " + json.dumps(str(tmp)) + "\n")
        for name in ("Teal", "Amber"):
            build_worker(tmp, env, work, name, Path(__file__).parent / "probes/live/worker")
    return binary, project, game


def build_worker(tmp, env, work, name, source):
    worker = tmp / name
    shutil.copytree(source, worker)
    (worker/"go.mod").write_text(f"module preview.test/{name.lower()}\n\ngo 1.27.0\n")
    with work.open("a") as stream:
        stream.write(f'use {json.dumps(str(worker))}\n')
    subprocess.run(["go", "build", "-buildvcs=false", "-mod=readonly", "-o", tmp/(name+"-initial"), "."],
                   cwd=worker, env=env, check=True)


def run(limit, plugins=False, budgets=DEFAULT_BUDGETS, ceilings=DEFAULT_VM):
    env = os.environ.copy()
    with tempfile.TemporaryDirectory(prefix="trogon-live-") as tmp:
        binary, project, game = prepare(integrate.ROOT / "integrated", Path(tmp), env, plugins, budgets, ceilings)
        print("Press F5 in Studio. Hold Space to fly and use A/D to steer.", flush=True)
        if plugins:
            print("C crashes Teal. M makes Amber allocate 48 MiB. R restarts stopped plugins.", flush=True)
            for name, rss, vm in zip(("Teal", "Amber"), budgets, ceilings):
                print(f"{name} has a {rss} MiB RSS budget and {vm} MiB hard virtual ceiling.", flush=True)
                print("Edit the flight increment and save to reload only this plugin:", game.parent / name / "main.go", flush=True)
            print("1/2 selects a plugin. -/= adjusts RSS by 64 MiB. [/] adjusts virtual memory by 128 MiB.", flush=True)
            print("Reload diagnostics:", game.parent / "reload.jsonl", flush=True)
            print("Edit limits in", game / "budgets.go", flush=True)
        print("Edit the temporary sky color and save to rebuild.", game / "main.go", flush=True)
        print("Closing Studio deletes this temporary project and source copy.", flush=True)
        return subprocess.call([binary, "-project", project, "-preview", game, "-preview-memory", str(limit)],
                               env=env)


def parse_args(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--memory-mib", type=int, default=0, help="Linux virtual memory ceiling per preview process in MiB")
    parser.add_argument("--plugins", action="store_true", help="Linux demo with independent companion plugins and live RSS")
    parser.add_argument("--teal-mib", type=int, help="Teal resident budget with --plugins (default 64 MiB)")
    parser.add_argument("--amber-mib", type=int, help="Amber resident budget with --plugins (default 32 MiB)")
    for name in ("teal", "amber"):
        parser.add_argument(f"--{name}-vm-mib", type=int,
                            help=f"{name.title()} hard virtual memory ceiling with --plugins (default 2048 MiB)")
    args = parser.parse_args(argv)
    virtual = (args.teal_vm_mib, args.amber_vm_mib)
    ceilings = tuple(default if n is None else n for n, default in zip(virtual, DEFAULT_VM))
    overrides = (args.teal_mib, args.amber_mib)
    if not args.plugins and any(n is not None for n in overrides + virtual):
        parser.error("companion budgets require --plugins")
    budgets = tuple(default if n is None else n for n, default in zip(overrides, DEFAULT_BUDGETS))
    try:
        budget_source(*budgets, *ceilings)
    except ValueError as exc:
        parser.error(str(exc))
    if args.plugins and (not sys.platform.startswith("linux") or not Path("/usr/bin/prlimit").exists()):
        parser.error("--plugins requires Linux and util-linux prlimit")
    if args.plugins and 0 < args.memory_mib < max(ceilings):
        parser.error("each plugin VM limit must fit within the inherited --memory-mib ceiling")
    if args.memory_mib < 0 or args.memory_mib >= 1 << 43:
        parser.error("invalid memory ceiling")
    return args.memory_mib << 20, args.plugins, budgets, ceilings


if __name__ == "__main__":
    raise SystemExit(run(*parse_args()))
