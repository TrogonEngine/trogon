"""Rehearse the consumer source edit that accompanies the SDK alpha.15 pin change."""
import argparse
import difflib
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
SDK = ROOT / "integrated/trogon"
VERSION = "v0.1.0-alpha.15"
PLAY = "github.com/trogonengine/playtest"
TROGON = "github.com/trogonengine/trogon"
WATERWORKS = "ebb580a6265c8ad5e586ad8a13394635d99936fb"
PATCH = Path(__file__).with_suffix(".patch")
ENV = dict(os.environ, GOWORK="off", GOFLAGS="-buildvcs=false", CGO_ENABLED="0", GOENV="off",
           GOPROXY="off", GONOPROXY="none")


def run(cwd, *args, status=0):
    p = subprocess.run(args, cwd=cwd, env=ENV, capture_output=True, timeout=600)
    if p.returncode != status:
        raise ValueError(f"{args[0]} {args[1]}: exit {p.returncode}: {p.stderr[:900].decode()}")
    return p.stdout


def sha(data):
    return hashlib.sha256(data).hexdigest()


def tag(cache, repo, module, version):
    # Independent check of modules without an existing consumer sum, including
    # the SDK itself. A module omits subtrees containing nested go.mod files.
    path = cache / (module + "@" + version)
    revision = run(repo, "git", "rev-parse", version+"^{commit}").decode().strip()
    tree = {}
    for line in run(repo, "git", "ls-tree", "-r", revision).decode().splitlines():
        meta, name = line.split("\t")
        tree[name] = meta.split()[2]
    nested = [n[:-6] for n in tree if n.endswith("/go.mod")]
    files = {n: h for n, h in tree.items() if not any(n.startswith(d) for d in nested)}
    actual = {}
    for file in path.rglob("*"):
        if file.is_file():
            b = file.read_bytes()
            actual[file.relative_to(path).as_posix()] = hashlib.sha1(b"blob %d\0" % len(b)+b).hexdigest()
    if files != actual:
        raise ValueError(f"cached files differ from {module}@{version}: {sorted(set(files)^set(actual))[:5]}")
    return dict(revision=revision, files=len(files), module=module, version=version)


def unpack(repo, spec, dest):
    with tarfile.open(fileobj=io.BytesIO(run(repo, "git", "archive", spec))) as archive:
        archive.extractall(dest, filter="data")


def snapshot(folder):
    return {p.relative_to(folder).as_posix(): sha(p.read_bytes()) for p in folder.rglob("*") if p.is_file()}


def phase(game, out, name, known):
    print(game.name, name, flush=True)
    sums = set((game / "go.sum").read_text().splitlines())
    if sums - known:
        raise ValueError(f"unrecorded module checksums: {sorted(sums-known)[:4]}")
    run(game, "go", "mod", "verify")
    graph = run(game, "go", "list", "-m", "-mod=readonly", "all").strip()
    run(game, "go", "build", "-mod=readonly", "./...")
    water = game.name == "waterworks"
    command = "playtest" if water else "lamps-playtest"
    binary = game.parent / (command+"-bin")
    run(game, "go", "build", "-mod=readonly", "-o", binary, "./cmd/"+command)
    data = run(game if water else game/"testdata", binary, status=0 if water else 1)
    lines = data.splitlines()
    if len(lines) != (17 if water else 3):
        raise ValueError("incomplete route coverage")
    rows = [json.loads(line) for line in lines]
    failures = [r["name"] for r in rows if r.get("failure")]
    if len({r["name"] for r in rows}) != len(lines) or failures != ([] if water else ["storm"]):
        raise ValueError("unexpected route failures or duplicate scenario")
    (out / (name+".jsonl")).write_bytes(data)
    (out / (name+".graph")).write_bytes(graph+b"\n")
    return dict(modules=len(graph.splitlines()), graph=sha(graph), routes=sha(data),
                cases=len(lines), exit=0 if water else 1, verified_sums=len(sums))


def consumer(game, out, pins, known):
    out.mkdir()
    water = game.name == "waterworks"
    files = ["go.mod", "go.sum"]
    saved = {n: (game / n).read_bytes() for n in files}
    before = snapshot(game)
    base = phase(game, out, "baseline", known)
    graph = dict(line.split() for line in (out / "baseline.graph").read_text().splitlines()[1:])
    changes = {k: v for k, v in pins.items() if k in graph and graph[k] != v}
    if not changes:
        raise ValueError("update would not change any module")
    patch = ["patch", "--batch", "--fuzz=0", "--no-backup-if-mismatch", "-p1", "-i", str(PATCH)]
    if water:
        run(game.parent, *patch, "--forward")
    run(game, "go", "mod", "edit", *(f"-require={k}@{v}" for k, v in sorted(changes.items())))
    run(game, "go", "mod", "tidy")
    with (out / "dependencies.diff").open("w") as f:
        for n in files:
            f.writelines(difflib.unified_diff(saved[n].decode().splitlines(True),
                         (game/n).read_text().splitlines(True), "a/"+n, "b/"+n))
    update = phase(game, out, "update", known)
    actual = dict(line.split() for line in (out / "update.graph").read_text().splitlines()[1:])
    mismatches = {p: v for p, v in pins.items() if p in actual and actual[p] != v}
    if mismatches or actual.get(TROGON if water else PLAY) != pins[TROGON if water else PLAY]:
        raise ValueError(f"wrong update pins: {mismatches}")
    if water:
        run(game, "go", "test", "-run", "^$", "./cmd/headless", "./game/characters")
        run(game, "go", "test", "-count=1", "-run", "^TestLicences$", ".")
        run(game.parent, *patch, "--reverse")
    for n, data in saved.items():
        (game/n).write_bytes(data)
    revert = phase(game, out, "revert", known)
    if snapshot(game) != before or revert != base or base["routes"] != update["routes"]:
        raise ValueError("route results changed or revert was incomplete")
    return dict(baseline=base, update=update, revert=revert, changed_pins=changes,
                sources_restored=True, identical_routes=True)


def rehearse(out):
    out.mkdir(parents=True, exist_ok=False)
    cache = Path(run(SDK, "go", "env", "GOMODCACHE").decode().strip())
    goroot = Path(run(SDK, "go", "env", "GOROOT").decode().strip())
    ENV.update(GOTOOLCHAIN="local", GOSUMDB="off", PATH=str(goroot/"bin")+os.pathsep+ENV["PATH"])
    tagged = [tag(cache, ROOT/"m13-m16/trogon", TROGON, VERSION)]
    for v in ("v0.1.0-alpha.2", "v0.1.0-alpha.3"):
        tagged.append(tag(cache, ROOT/"playtest", PLAY, v))
    if (cache / (TROGON+"@"+VERSION) / "go.mod").read_bytes() != (SDK/"go.mod").read_bytes():
        raise ValueError("SDK requirement drift")
    mod = json.loads(run(SDK, "go", "mod", "edit", "-json"))
    if mod.get("Replace"):
        raise ValueError("candidate has new fork replacements")
    pins = {row["Path"]: row["Version"] for row in mod["Require"]}
    pins[TROGON] = VERSION
    known = set((SDK/"go.sum").read_text().splitlines())
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp)
        water, lamps = home/"waterworks", home/"lamps"
        unpack(ROOT/"waterworks", WATERWORKS, water)
        unpack(ROOT/"playtest", tagged[1]["revision"]+":example/lamps", lamps)
        known.update((water/"go.sum").read_text().splitlines())
        for t in tagged:
            m, v = t["module"], t["version"]
            d = json.loads(run(home, "go", "mod", "download", "-json", m+"@"+v))
            known.update([f"{m} {v} {d['Sum']}", f"{m} {v}/go.mod {d['GoModSum']}"])
        (lamps/"go.mod").write_text("module lamps\n\ngo 1.27.0\n\nrequire "+PLAY+" "+tagged[1]["version"]+"\n")
        run(lamps, "go", "mod", "tidy")
        report = dict(tags=tagged, waterworks_revision=WATERWORKS, patch_sha256=sha(PATCH.read_bytes()),
                      toolchain=run(SDK, "go", "version").decode().strip(), workspace="off")
        for game in (lamps, water):
            report[game.name] = consumer(game, out/game.name, pins, known)
        missing = "v0.1.0-alpha.999999"
        diagnostic = json.loads(run(water, "go", "mod", "download", "-json", TROGON+"@"+missing, status=1))
        if (diagnostic["Path"] != TROGON or diagnostic["Version"] != missing
                or TROGON+"@"+missing not in diagnostic["Error"]):
            raise ValueError("unavailable SDK pin was not identified")
        report["unavailable"] = diagnostic
        (out/"result.json").write_text(json.dumps(report, indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    rehearse(parser.parse_args().out.resolve())
