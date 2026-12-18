"""Prepare private Go modules, then consume them with empty caches and GOWORK=off."""
import argparse
import difflib
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

import integrate
import inventory

ROOT = integrate.ROOT
STAGE = ROOT / "integrated"
MANIFEST = ROOT / "output/integration/E02/air.json"
ZIP = Path(__file__).parent.resolve() / "workflows/modulezip.go"
PACKAGING = ZIP.parent.parent / "packaging.patch"
ORG = "github.com/trogonengine/"
SDK = ORG+"trogon"
LINT = "trogon/tools/lint"
NAMES = (*integrate.DEPENDENCIES, "render", "editor-src", "trogon")


def run(cwd, env, *cmd, log=None):
    p = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, timeout=1200)
    if log:
        log.write_bytes(p.stdout + p.stderr)
    if p.returncode:
        raise ValueError(f"{cwd.name}: {cmd[0]} {' '.join(map(str,cmd[1:3]))} failed: "
                         + (p.stdout + p.stderr)[-1750:].decode(errors="replace"))
    return p.stdout.decode()


def require(ok, message):
    if not ok:
        raise ValueError(message)


def dump(path, data):
    path.write_text(json.dumps(data, indent=2, sort_keys=True)+"\n")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def files(root):
    return {p.relative_to(root).as_posix(): digest(p) for p in sorted(root.rglob("*")) if p.is_file()}


def order(requires):
    """Only local edges can delay a build. Reject a cycle before writing archives."""
    done = []
    while len(done) < len(requires):
        ready = sorted(n for n in requires if n not in done and not ((requires[n] & requires.keys()) - set(done)))
        require(ready, f"local module cycle: {sorted(requires.keys()-set(done))}")
        done.extend(ready)
    return done


def toolchain():
    env = dict(os.environ, GOENV="off", GOWORK="off", GONOPROXY="none", GOPROXY="off",
               GOFLAGS="-buildvcs=false -modcacherw", CGO_ENABLED="0", GOD3_GFX_BACKEND="software",
               GOTOOLCHAIN="auto", GOTELEMETRY="off")
    config = json.loads(run(STAGE/"trogon", env, "go", "env", "-json", "GOROOT", "GOMODCACHE", "GOVERSION"))
    require(config["GOVERSION"] == "go1.27.1", "use the SDK's pinned toolchain")
    # The toolchain is resolved before switching to a private cache and offline sums.
    env.update(PATH=config["GOROOT"]+"/bin"+os.pathsep+env["PATH"], GOTOOLCHAIN="local")
    return env, Path(config["GOMODCACHE"])/"cache/download"


def isolated(env, cache, *proxies):
    cache.mkdir()
    return dict(env, GOMODCACHE=str(cache), GOPROXY=",".join(p.as_uri() for p in proxies), GOSUMDB="off")


def lines(path):
    return path.read_text().splitlines(True) if path.exists() else []


def sums(path):
    return set(path.read_text().splitlines()) if path.exists() else set()


def trusted():
    result = sums(STAGE/"go.work.sum")
    for directory in (*NAMES, LINT):
        result.update(sums(STAGE/directory/"go.sum"))
    return result


def check_sums(folder, known):
    extra = sums(folder/"go.sum") - known
    require(not extra, f"{folder.name}: unchecked sums {sorted(extra)[:5]}")


def graph(folder, env):
    lines = run(folder, env, "go", "list", "-mod=readonly", "-m", "all").splitlines()
    require(lines and len(lines[0].split()) == 1 and all(len(s.split()) == 2 for s in lines[1:]),
            f"{folder.name}: workspace members or replacements in graph")
    return dict(line.split() for line in lines[1:])


def package(folder, env, helper, proxy, module, version):
    base = proxy/module/"@v"
    base.mkdir(parents=True)
    checksums = run(folder, env, helper, module, version, folder, base/(version+".zip")).splitlines()
    shutil.copyfile(folder/"go.mod", base/(version+".mod"))
    # A deterministic timestamp for the file proxy. No Git tag or release date is implied.
    dump(base/(version+".info"), dict(Version=version, Time="1970-01-01T00:00:00Z"))
    (base/"list").write_text(version+"\n")
    return checksums


def local_version(base, source_hash):
    # Keep the selected module's release line. In particular, a v0.1.0 pin
    # loses to the v0.56.1-0.* Platform requirement inherited from UI.
    release = base.partition("-")[0] if base else "v0.1.0"
    if release == "v0.0.0":
        release = "v0.1.0"
    return release + "-alpha.local.h" + source_hash[:24]


def prepare(out, tmp, selection, env, mirror):
    modules, proxy = out/"modules", out/"proxy"
    proxy.mkdir()
    for name in NAMES:
        shutil.copytree(STAGE/name, modules/name)
    run(modules, env, "patch", "--batch", "--forward", "--fuzz=0", "-p1", "-i", PACKAGING)
    helper = tmp/"modulezip"
    run(modules/LINT, env, "go", "build", "-mod=readonly", "-o", helper, ZIP)
    env = isolated(env, tmp/"build-cache", proxy, mirror)
    known = trusted()
    paths, requires = {}, {}
    for name in NAMES:
        mod = json.loads(run(modules/name, env, "go", "mod", "edit", "-json"))
        key = mod["Module"]["Path"]
        require(not mod.get("Replace") and key.startswith(ORG) and key not in paths, f"invalid module {key}")
        paths[key] = name
        requires[key] = {r["Path"] for r in mod.get("Require", [])}
    bases = json.loads((STAGE/"selection.json").read_text())["bases"]
    records = {}
    for key in order(requires):
        name = paths[key]
        print("pack", name, flush=True)
        folder = modules/name
        update = [f"-require={dep}@{records[dep]['version']}" for dep in sorted(requires[key] & paths.keys())]
        if update:
            run(folder, env, "go", "mod", "edit", *update)
        run(folder, env, "go", "mod", "tidy")
        check_sums(folder, known)
        # Local prereleases sort above the existing numeric alpha tags. Each
        # version includes its own source tree and transitive pin changes.
        version = local_version(bases.get(name, {}).get("version"), inventory.digest(files(folder)))
        (folder/"VERSION").write_text(version+"\n")
        changes = []
        for f in ("go.mod", "go.sum", "VERSION"):
            changes.extend(difflib.unified_diff(lines(STAGE/name/f),
                           lines(folder/f), "a/"+f, "b/"+f))
        (out/(name+".diff")).write_text("".join(changes))
        checksums = package(folder, env, helper, proxy, key, version)
        known.update(checksums)
        records[key] = dict(directory=name, version=version, checksums=checksums, source=inventory.digest(files(folder)))
    matrix = json.loads(run(modules/"trogon", env, "bash", "packaging/plugins.sh", "matrix"))
    pins = {r["path"]: r["version"] for r in matrix["modules"]}
    require(matrix["sdk"] == records[SDK]["version"] and not matrix["replacements"], "invalid SDK matrix")
    require(all(pins.get(m) == item["version"] for m, item in records.items() if m != SDK), "SDK omitted local pin")
    dump(out/"versions.json", matrix)
    return dict(selection=selection, modules=records, versions=digest(out/"versions.json"), proxy=files(proxy),
                packaging=digest(PACKAGING), archive_tool=digest(ZIP))


def check_stage(out, source, selection):
    require(source["selection"] == selection, "engine selection changed")
    require(source["packaging"] == digest(PACKAGING) and source["archive_tool"] == digest(ZIP),
            "staging tools changed")
    require(digest(out/"versions.json") == source["versions"], "changed version matrix")
    require(files(out/"proxy") == source["proxy"], "changed module proxy")
    require({r["directory"] for r in source["modules"].values()} == set(NAMES), "missing module")
    for module, item in source["modules"].items():
        require(inventory.digest(files(out/"modules"/item["directory"])) == item["source"],
                f"{module}: source drift")


def check_module(folder, env, known, expected):
    original = files(folder)
    run(folder, env, "go", "mod", "tidy")
    check_sums(folder, known)
    selected = graph(folder, env)
    for name in selected.keys() & expected.keys():
        require(selected[name] == expected[name], f"{folder.name}: {name} selected {selected[name]}")
    require(run(folder, env, "go", "mod", "verify").strip() == "all modules verified",
            f"{folder.name}: verification incomplete")
    # A single main package otherwise drops a binary into the source directory.
    run(folder, env, "go", "build", "-mod=readonly", "-o", os.devnull, "./...")
    require(files(folder) == original, f"{folder.name}: second tidy or build changed files")
    return selected


def tests(folder, env, package, names, log):
    output = run(folder, env, "go", "test", "-count=1", "-mod=readonly", "-v", package,
                 "-run", "^("+"|".join(names)+")$", log=log)
    passed = {line.split()[2] for line in output.splitlines() if line.startswith("--- PASS: ")}
    require(passed == set(names), f"missing required tests in {log.name}: {set(names)-passed}")


def external(out, tmp, env, known, pins):
    # Only an SDK pin and example source are supplied to this independent
    # consumer. Use the packaged editor and example data from the cache.
    game = tmp/"consumer"
    game.mkdir()
    (game/"go.mod").write_text("module example.org/session\n\ngo 1.27.0\n\nrequire "+SDK+" "+pins[SDK]+"\n")
    run(game, env, "go", "mod", "download", SDK)
    cache = Path(env["GOMODCACHE"])
    sdk = cache/(SDK+"@"+pins[SDK])
    shutil.copyfile(sdk/"examples/multiplayer/main.go", game/"main.go")
    editor = ORG+"editor"
    run(game, env, "go", "mod", "download", editor)
    example = cache/(editor+"@"+pins[editor])/"examples/minimal"
    (game/"studio").mkdir()
    shutil.copyfile(example/"main.go", game/"studio/main.go")
    run(game, env, "go", "mod", "tidy")
    selected = check_module(game, env, known, pins)
    require(all(selected.get(k) == v for k,v in pins.items()), "consumer is missing SDK pins")
    output = run(game, env, "go", "run", "-mod=readonly", ".", log=out/"multiplayer.log")
    require("Both players confirmed tick " in output, "multiplayer reconnection was not observed")
    # A direct command import exercises the editor files in the downloaded zip.
    output = run(game, env, "go", "run", "-mod=readonly", "./studio", "-project", example,
                 log=out/"minimal.log")
    require("save and reopen passed" in output, "editor check did not complete")
    check_sums(game, known)
    return selected


def validate(out, tmp, source, env, mirror):
    known = trusted()
    pins = {}
    for module, item in source["modules"].items():
        known.update(item["checksums"])
        pins[module] = item["version"]
    # Cache 1 is discarded after preparation. Start fresh here and again for
    # the external application so no main module can supply missing inputs.
    proxy = out/"proxy"
    standalone = isolated(env, tmp/"standalone-cache", proxy, mirror)
    graphs = {}
    for name in NAMES:
        print("standalone", name, flush=True)
        folder = out/"modules"/name
        graphs[name] = check_module(folder, standalone, known, pins)
    selected = json.loads((STAGE/"selection.json").read_text())["graph"]["modules"]
    expected = {m: n["version"] for m,n in selected.items() if not n.get("local")}
    expected.update({k: v for k,v in pins.items() if k != SDK})
    drift = {m: [expected.get(m), graphs["trogon"].get(m)] for m in sorted(expected.keys() | graphs["trogon"].keys())
             if expected.get(m) != graphs["trogon"].get(m)}
    require(not drift, f"SDK differs from integration graph: {drift}")
    tests(out/"modules/render", standalone, ".", ["TestCloudShadowUniform","TestCloudShadowImage","TestCloudShadowFog"],
          out/"cloud.log")
    tests(out/"modules/trogon", standalone, "./cmd/internal/integration",
          ["TestPhysicsStationaryStore", "TestPhysicsDeterministic"], out/"physics.log")
    run(out/"modules/trogon", standalone, "bash", "packaging/plugins.sh", "check", log=out/"plugins.log")
    print("external consumer", flush=True)
    graphs["consumer"] = external(out, tmp, isolated(env, tmp/"consumer-cache", proxy, mirror), known, pins)
    dump(out/"graphs.json", graphs)


def build(out):
    info = json.loads(MANIFEST.read_text())
    selection = integrate.verify(STAGE, info)
    out.mkdir(parents=True, exist_ok=False)
    env, mirror = toolchain()
    with tempfile.TemporaryDirectory() as work:
        tmp = Path(work)
        source = prepare(out, tmp, selection, env, mirror)
        dump(out/"source.json", source)
        validate(out, tmp, source, env, mirror)
        check_stage(out, source, integrate.verify(STAGE, info))
    report = dict(selection=selection, modules=len(source["modules"]), workspace="off", published=False,
                  empty_module_caches=3, files={name: digest(out/name) for name in
                  ("source.json", "graphs.json", "versions.json", "cloud.log", "physics.log", "plugins.log",
                   "multiplayer.log", "minimal.log")})
    dump(out/"result.json", report)


def verify(out):
    selection = integrate.verify(STAGE, json.loads(MANIFEST.read_text()))
    result = json.loads((out/"result.json").read_text())
    expected = {"source.json", "graphs.json", "versions.json", "cloud.log", "physics.log",
                "plugins.log", "multiplayer.log", "minimal.log"}
    require(result["selection"] == selection and result["files"] == {n:digest(out/n) for n in expected},
            "report inputs differ")
    check_stage(out, json.loads((out/"source.json").read_text()), selection)
    print("Verified", selection, file=sys.stderr)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    (verify if args.verify else build)(args.out.resolve())
