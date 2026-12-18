"""Offline source and module selection audit for the Trogon Go workspaces."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

WORKSPACES = (Path("."), Path("m11-m12"), Path("m13-m16"))
# Executables adjacent to go.work are not the Studio source tree.
LAUNCHERS = ("editor", "editor-agents")


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def run(cwd, *cmd, work="off"):
    # Caller environment (in particular GOFLAGS=-modfile=...) must not
    # silently select a fourth dependency set. Resolution is cache-only.
    env = dict(os.environ, GOWORK=str(work), GOPROXY="off", GONOPROXY="none",
               GOFLAGS="", GOENV="off", GIT_OPTIONAL_LOCKS="0")
    p = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True)
    if p.returncode:
        raise ValueError(f"{cwd}: {' '.join(cmd)} failed: {p.stderr.strip()}")
    return p.stdout


def versioned(root, wd):
    """Return revision and working/index changes relative to the module."""
    repo = root / wd
    while repo != root and not (repo / ".git").exists():
        repo = repo.parent
    if not ((repo / ".git" / "HEAD").is_file() or (repo / ".git").is_file()):
        return {"repository": None}, {}
    prefix = (root / wd).relative_to(repo)
    head, shallow = run(repo, "git", "rev-parse", "HEAD", "--is-shallow-repository").split()
    changes = {}
    for row in run(repo, "git", "status", "--porcelain=v1", "--no-renames",
                   "--ignored", "-z", "-uall", "--", str(prefix)).split("\0"):
        if row:
            changes[str(Path(row[3:]).relative_to(prefix))] = row[:2]
    # Staging a different revision of a file without changing the working
    # bytes must invalidate the evidence, too.
    index = run(repo, "git", "ls-files", "--stage", "-z", "--", str(prefix))
    return {"repository": str(repo.relative_to(root)), "head": head,
            "shallow": shallow == "true", "index_sha256": digest(index)}, changes


def describe(path, state):
    if path.is_symlink() or not path.is_file():
        raise ValueError(f"expected a regular file: {path}")
    with path.open("rb") as stream:
        magic = stream.read(4)
        stream.seek(0)
        sha = hashlib.file_digest(stream, "sha256").hexdigest()
    artifact = state in ("??", "!!", "outside") and (
        magic in (b"\x7fELF", b"\0asm") or magic.startswith(b"MZ"))
    kind = "executable" if artifact else "ignored" if state == "!!" else "source"
    return {"kind": kind, "state": state, "sha256": sha, "mode": path.stat().st_mode & 0o777}


def module_files(root, wd, members):
    info, changes = versioned(root, wd)
    records = {}
    default = "  " if info["repository"] else "unversioned"
    for base, dirs, names in os.walk(root / wd, onerror=raise_error):
        here = Path(base).relative_to(root)
        # A nested workspace member, e.g. ui/style, owns its own files.
        dirs[:] = [d for d in dirs if d != ".git" and here / d not in members]
        for d in dirs:
            if (root / here / d).is_symlink():
                raise ValueError(f"directory symlink in module: {here / d}")
        for name in names:
            if name == ".git":
                continue
            path = here / name
            rel = str(path.relative_to(wd))
            records[rel] = describe(root / path, changes.get(rel, default))
    nested = [d for d in members if d != wd and d.is_relative_to(wd)]
    for rel, state in changes.items():
        if "D" in state and rel not in records and not any((wd / rel).is_relative_to(d) for d in nested):
            records[rel] = {"kind": "deleted", "state": state}
    info["files"] = records
    info["source_sha256"] = digest({name: (f["sha256"], f["mode"]) for name, f in records.items()
                                    if f["kind"] == "source"})
    return info


def raise_error(exc):
    raise exc


def layout(root):
    members = set()
    workspaces = {}
    for wd in WORKSPACES:
        path = root / wd / "go.work"
        data = json.loads(run(root / wd, "go", "work", "edit", "-json", str(path), work=path))
        if data.get("Replace"):
            raise ValueError(f"unexpected go.work replacements in {wd}, review before capturing")
        uses = []
        for entry in data["Use"]:
            disk = Path(entry["DiskPath"])
            if disk.is_absolute():
                raise ValueError(f"absolute workspace member: {disk}")
            member = (path.parent / disk).resolve().relative_to(root)
            members.add(member)
            uses.append(str(member))
        files = {name: describe(root / wd / name, "workspace") for name in ("go.work", "go.work.sum")
                 if (root / wd / name).exists()}
        workspaces[str(wd)] = {"go": data["Go"], "use": sorted(uses), "files": files}
    return members, workspaces


def selected(text, stage):
    # go list emits a sequence of JSON objects. Exclude absolute cache paths
    # and cache-dependent metadata such as download times and local sums.
    result = {}
    decoder = json.JSONDecoder()
    while text.strip():
        text = text.lstrip()
        item, n = decoder.raw_decode(text)
        text = text[n:]
        source = item.get("Replace", item)
        entry = {"version": item.get("Version"), "go": source.get("GoVersion")}
        if item.get("Main"):
            entry["local"] = str(Path(item["Dir"]).relative_to(stage))
        elif "Replace" in item:
            if not source.get("Version"):
                raise ValueError(f"local replacement not recorded: {source['Path']}")
            entry["replace"] = source["Path"] + "@" + source["Version"]
        result[item["Path"]] = entry
    if not result:
        raise ValueError("empty module selection")
    return result


def resolve(stage, wd, workspace):
    work = stage / wd / "go.work" if workspace else "off"
    def go(*args):
        return run(stage / wd, "go", *args, work=work)
    nodes = selected(go("list", "-m", "-json", "all"), stage)
    edges = sorted(go("mod", "graph").splitlines())
    return {"toolchain": go("env", "GOVERSION").strip(), "modules": nodes,
            "edges": edges, "graph_sha256": digest([nodes, edges])}


def copy_inputs(root, dest, info, metadata_only):
    for group in ("workspaces", "modules"):
        for wd, item in info[group].items():
            for name, f in item["files"].items():
                if f["kind"] != "source":
                    continue
                if metadata_only and group == "modules" and name not in ("go.mod", "go.sum"):
                    continue
                path = Path(wd) / name
                target = dest / path
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy(root / path, target)
                if describe(target, f["state"]) != f:
                    raise ValueError(f"input changed during copy: {path}")


def divergences(modules):
    """Attribute each difference to an upstream revision or a local change."""
    by_path = {}
    for wd, module in modules.items():
        by_path.setdefault(module["path"], []).append(wd)
    result = {}
    for path, dirs in by_path.items():
        if len(dirs) < 2:
            continue
        names = set().union(*(modules[d]["files"] for d in dirs))
        differences = {}
        for name in sorted(names):
            files = [modules[d]["files"].get(name, {}) for d in dirs]
            if len({(f.get("sha256"), f.get("mode")) for f in files}) == 1:
                continue
            if any(f.get("kind") in ("ignored", "executable") for f in files):
                cause = "artifact"
            elif any(f.get("state", "  ") != "  " for f in files):
                cause = "local"
            else:
                cause = "revision"
            differences[name] = cause
        result[path] = {"directories": dirs, "differences": differences}
    return result


def inspect(root, copy=None, expected=None):
    root = root.resolve()
    members, workspaces = layout(root)
    if copy is not None:
        copy = copy.resolve()
        if any(copy.is_relative_to(root / wd) for wd in members):
            raise ValueError("copy destination inside an audited module")
    modules = {str(m): module_files(root, m, members) for m in sorted(members)}
    info = {"workspaces": workspaces, "modules": modules,
            "launchers": {p: describe(root / p, "outside") for p in LAUNCHERS if (root / p).is_file()}}
    # Go can update go.work.sum even while listing modules. Only ever
    # resolve inside the disposable tree, including for GOWORK=off.
    with tempfile.TemporaryDirectory() as tmp:
        stage = Path(tmp).resolve()
        copy_inputs(root, stage, info, True)
        for wd, item in modules.items():
            mod = json.loads(run(stage / wd, "go", "mod", "edit", "-json"))
            if any(not r["New"].get("Version") for r in mod.get("Replace") or []):
                raise ValueError(f"untracked local dependency in {wd}/go.mod")
            item.update(path=mod["Module"]["Path"], go=mod["Go"], toolchain=mod.get("Toolchain"))
            item["standalone"] = resolve(stage, wd, False)
        for wd, item in workspaces.items():
            item["workspace"] = resolve(stage, wd, True)
            found = sorted(m["local"] for m in item["workspace"]["modules"].values() if "local" in m)
            if found != item["use"]:
                raise ValueError(f"workspace members differ in {wd}: {found}")
        changes = {}
        for group in (modules, workspaces):
            for wd, item in group.items():
                for name in ("go.mod", "go.sum") if group is modules else ("go.work", "go.work.sum"):
                    path = Path(wd) / name
                    if (stage / path).exists():
                        new = describe(stage / path, "generated")["sha256"]
                        if new != item["files"].get(name, {}).get("sha256"):
                            changes[str(path)] = new
        info["resolution_writes"] = changes
    info["divergences"] = divergences(modules)
    report = {"sha256": digest(info), **info}
    if expected is not None:
        compare(expected, report)
    if copy is not None:
        copy.mkdir(parents=True, exist_ok=False)
        copy_inputs(root, copy, info, False)
        for group, mode in ((modules, "standalone"), (workspaces, "workspace")):
            for wd, item in group.items():
                if resolve(copy, wd, mode == "workspace") != item[mode]:
                    raise ValueError(f"isolated selection differs for {wd} ({mode})")
        # Preserve the exact inputs even if resolution added checksums.
        for name in changes:
            if (root / name).exists():
                shutil.copy(root / name, copy / name)
            else:
                (copy / name).unlink()
    return report


def compare(old, current):
    body = dict(old)
    if body.pop("sha256", None) != digest(body):
        raise ValueError("invalid manifest checksum")
    if old == current:
        return
    errors = []
    for group in ("workspaces", "modules"):
        for wd in sorted(old[group].keys() | current[group].keys()):
            a, b = (report[group].get(wd, {}) for report in (old, current))
            if a == b:
                continue
            left, right = a.get("files", {}), b.get("files", {})
            files = [str(Path(wd) / name) for name in sorted(left.keys() | right.keys())
                     if left.get(name) != right.get(name)]
            errors.extend(files or [f"{wd} revision or resolution"])
    for field in ("launchers", "resolution_writes"):
        if old[field] != current[field]:
            errors.append(field)
    raise ValueError("inventory differs: " + ", ".join(errors[:20]))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument("--copy", type=Path, help="also verify a new isolated source checkout")
    output = parser.add_mutually_exclusive_group(required=True)
    output.add_argument("--write", type=Path, help="create a new manifest")
    output.add_argument("--verify", type=Path, help="compare against an existing manifest")
    args = parser.parse_args()
    try:
        expected = json.loads(args.verify.read_text()) if args.verify else None
        if args.verify and not isinstance(expected, dict):
            raise ValueError("invalid manifest")
        report = inspect(args.root, args.copy, expected)
        if args.write:
            with args.write.open("x") as stream:
                json.dump(report, stream, sort_keys=True, indent=2)
                stream.write("\n")
        print(f"{report['sha256']}  {len(report['workspaces'])} workspaces, {len(report['modules'])} modules")
        for name in report["resolution_writes"]:
            print(f"Go would update {name} during resolution", file=sys.stderr)
    except (OSError, ValueError, KeyError) as err:
        parser.error(str(err))


if __name__ == "__main__":
    main()
