"""Trace frozen GoGPU edits to exact ancestor blobs in the selected platform fork."""
import argparse
from collections import Counter, defaultdict
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

import integrate
import inventory

ROOT = integrate.ROOT
MODULE = "github.com/trogonengine/platform"
TEST = re.compile(rb"^func (Test[A-Z0-9_]\w*)\(", re.M)


def require(ok, why):
    if not ok:
        raise ValueError(why)


def git(repo, *args):
    return subprocess.check_output(["git", "--no-replace-objects", "-C", repo, *args],
                                   env=dict(os.environ, GIT_OPTIONAL_LOCKS="0", GIT_NO_LAZY_FETCH="1"))


def cache_repo(cache):
    for cfg in sorted((cache / "cache/vcs").glob("*/config")):
        if re.search(r"(?im)^\s*url\s*=\s*https://github.com/trogonengine/platform(?:\.git)?\s*$",
                     cfg.read_text()):
            return cfg.parent
    raise ValueError("supply --repo with an offline Git history for the selected platform fork")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def blob(data):
    return hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest()


def history(repo, base, rev):
    # Include each merge relative to each parent. A blob introduced on a
    # topic branch can be replaced before the next first-parent commit.
    entries = {}
    commit = None
    log = git(repo, "log", "--format=commit %H", "--raw", "--no-abbrev", "--reverse",
              "--diff-merges=separate", "--no-renames", f"{base}..{rev}")
    for line in log.decode().splitlines():
        if line.startswith("commit "):
            commit = line.split()[1]
        elif line.startswith(":"):
            raw, path = line.split("\t", 1)
            entries.setdefault((path, raw.split()[3]), commit)
    return entries


def classify(name, contents, selected, ancestors):
    if name == "ROADMAP.md":
        require(b"Independent Render Thread" in contents and b"internal/thread/renderloop.go" in contents,
                "review the roadmap change")
        return "documentation", "Preserve the fork's release roadmap. The local edit only replaces a research link with implementation links."
    require((name, blob(contents)) in ancestors, f"{name}: no matching blob at this path in selected ancestry")
    if contents == selected:
        return "identical", "Exact platform source"
    renamed = contents.replace(b"github.com/gogpu/gogpu", MODULE.encode()).replace(
        b"github.com/gogpu/wgpu", b"github.com/trogonengine/gpu").replace(
        b"github.com/go-webgpu/goffi", b"github.com/trogonengine/goffi")
    if renamed == selected:
        return "relocated", "Only module path substitutions"
    return "evolved", "Exact ancestor followed by fork edits. Keep the selected fork revision."


def original_files(repo, snapshot, local):
    """Read the recorded working tree without switching or changing the user's checkout."""
    if snapshot is None:
        require(inventory.module_files(ROOT, Path("gogpu"), set())["source_sha256"] == local["source_sha256"],
                "working files changed since the inventory")
        return {name: (ROOT / "gogpu" / name).read_bytes()
                for name, item in local["files"].items() if item["state"] != "  "}

    require(repo and re.fullmatch("[a-f0-9]{40}", snapshot), "supply the repository and full snapshot commit")
    require(git(repo, "show", "-s", "--format=%P", snapshot).decode().strip() == local["head"],
            "snapshot parent differs from inventory")
    # Verify every path, file mode and byte, including files that were clean.
    # Read Git blobs directly to avoid checkout filters and archive exclusions.
    expected = {name: item for name, item in local["files"].items() if item["kind"] == "source"}
    changed = {}
    for row in git(repo, "ls-tree", "-rz", snapshot).split(b"\0"):
        if not row:
            continue
        header, raw = row.split(b"\t", 1)
        mode, kind, oid = header.decode().split()
        name = raw.decode()
        item = expected.pop(name, None)
        require(item and kind == "blob" and int(mode, 8) == 0o100000 | item["mode"],
                f"unexpected snapshot path or mode: {name}")
        data = git(repo, "cat-file", "blob", oid)
        require(digest(data) == item["sha256"], f"snapshot differs from inventory: {name}")
        if item["state"] != "  ":
            changed[name] = data
    require(not expected, f"snapshot missing files: {sorted(expected)}")
    return changed


def trace(info, source, repo=None, snapshot=None):
    integrate.verify(source, info)
    local = info["modules"]["gogpu"]
    originals = original_files(repo, snapshot, local)
    selection = json.loads((source / "selection.json").read_text())
    member = selection["graph"]["modules"][MODULE]
    sdk = info["modules"]["m13-m16/trogon"]["standalone"]
    local_platform = member.get("local") == "platform"
    version = selection["bases"]["platform"]["version"] if local_platform else member["version"]
    require(version == sdk["modules"][MODULE]["version"], "check both platform selections separately")
    cache = Path(inventory.run(source / "trogon", "go", "env", "GOMODCACHE").strip())
    repo = repo or cache_repo(cache)
    pin = cache / "cache/download" / MODULE / "@v" / (version + ".info")
    revision = json.loads(pin.read_text())["Origin"]["Hash"]
    require(re.fullmatch("[a-f0-9]{40}", revision) and version.endswith(revision[:12]), "unexpected platform pin")
    base = local["head"]
    git(repo, "merge-base", "--is-ancestor", base, revision)
    ancestors = history(repo, base, revision)
    files = {}
    for name, meta in sorted(local["files"].items()):
        if meta["state"] == "  ":
            continue
        original = originals[name]
        require(digest(original) == meta["sha256"], f"local bytes changed: {name}")
        selected = git(repo, "show", f"{revision}:{name}")
        require(selected == (cache / f"{MODULE}@{version}" / name).read_bytes(),
                f"module cache differs from selected commit: {name}")
        if local_platform:
            selected = (source / "platform" / name).read_bytes()
        state, reason = classify(name, original, selected, ancestors)
        old = ancestors.get((name, blob(original)))
        if old:
            require(git(repo, "show", f"{old}:{name}") == original, f"wrong ancestor: {name}")
        tests = sorted(t.decode() for t in TEST.findall(original)) if name.endswith("_test.go") else []
        require(set(tests) <= {t.decode() for t in TEST.findall(selected)}, f"missing regression in {name}")
        files[name] = dict(input=digest(original), output=digest(selected), ancestor=old, state=state,
                           reason=reason, tests=tests)
    return dict(inventory=info["sha256"], module=MODULE, version=version, base=base, revision=revision, snapshot=snapshot,
                local=selection["sources"].get("platform"),
                counts=dict(Counter(row["state"] for row in files.values())), files=files)


def test_status(files, path):
    name = Path(path).name
    if name in files.get("TestGoFiles", []) or name in files.get("XTestGoFiles", []):
        return "missing"
    require(name in files.get("IgnoredGoFiles", []), f"unaccounted test file: {path}")
    return "excluded by build"


def successful(record):
    return (record["code"] == 0 and record["counts"].get("pass", 0) > 0
            and record["counts"].keys() <= {"pass", "excluded by build"})


def cross_build(source, cases, excluded, env, out):
    """Check that each excluded witness links on its platform. Never execute it."""
    targets = defaultdict(list)
    for name in sorted(excluded):
        package, test = name.rsplit("/", 1)
        path = cases[package][test]
        if path.endswith("_windows_test.go"):
            target = "windows"
        elif path.endswith("_darwin_test.go") or "/darwin/" in path:
            target = "darwin"
        else:
            raise ValueError(f"check build constraints manually for {path}")
        targets[target, package].append(test)
    rows = []
    with tempfile.TemporaryDirectory() as tmp:
        for (target, package), tests in sorted(targets.items()):
            binary = Path(tmp) / (target + "-" + package.split("/")[-1] + ".test")
            settings = dict(env, GOOS=target, GOARCH="amd64")
            subprocess.run(["go", "test", "-c", "-mod=readonly", "-o", binary, package],
                           env=settings, cwd=source / "trogon", check=True)
            symbols = subprocess.check_output(["go", "tool", "nm", binary], env=env,
                                              cwd=source / "trogon", text=True)
            names = {line.split()[-1] for line in symbols.splitlines() if line.strip()}
            for test in tests:
                require(package+"."+test in names, f"no linked symbol for {test} on {target}")
            rows.append(dict(goos=target, goarch="amd64", package=package, linked=tests,
                             sha256=digest(binary.read_bytes())))
    (out / "cross.json").write_text(json.dumps(dict(executed=False, mode="combined", builds=rows),
                                               indent=2, sort_keys=True)+"\n")


def exercise(source, report, out):
    cases = defaultdict(dict)
    for path, row in report["files"].items():
        package = str(Path(MODULE) / Path(path).parent)
        for test in row["tests"]:
            require(test not in cases[package], f"ambiguous test {package}/{test}")
            cases[package][test] = path
    records = {}
    for mode in ("standalone", "combined"):
        env = dict(os.environ, GOFLAGS="-buildvcs=false", CGO_ENABLED="0", GOPROXY="off", GONOPROXY="none",
                   GOENV="off", GOWORK="off" if mode == "standalone" else str(source / "go.work"),
                   GOGPU_BACKEND="software", GOD3_GFX_BACKEND="software")
        for var in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS"):
            env.pop(var, None)
        def go(*args):
            return subprocess.check_output(["go", *args], cwd=source / "trogon", env=env, text=True)
        node = json.loads(go("list", "-m", "-json", MODULE))
        if mode == "combined" and report["local"]:
            require(node.get("Main") and Path(node["Dir"]) == source / "platform", "unexpected platform member")
        else:
            require(node["Version"] == report["version"] and "Replace" not in node, "unexpected pin")
        facts = json.loads(go("env", "-json", "GOOS", "GOARCH", "GOVERSION"))
        selected = {}
        for package in cases:
            files = json.loads(go("list", "-e", "-json", package))
            for test, path in cases[package].items():
                selected[package + "/" + test] = test_status(files, path)
        required = {n for n, state in selected.items() if state == "missing"}
        require(required, "no runnable platform tests")
        pattern = "^(" + "|".join(sorted(k.rsplit("/", 1)[1] for k in required)) + ")$"
        packages = sorted({k.rsplit("/", 1)[0] for k in required})
        log = out / f"{mode}.jsonl"
        with log.open("xb") as stream:
            proc = subprocess.run(["go", "test", "-json", "-mod=readonly", "-count=1", "-timeout=90s",
                                   "-run", pattern, *packages], env=env, cwd=source / "trogon", stdout=stream,
                                  stderr=subprocess.STDOUT)
        for line in log.read_text().splitlines():
            if not line.startswith("{"):
                continue
            event = json.loads(line)
            key = event.get("Package", "") + "/" + event.get("Test", "")
            if key in required and event.get("Action") in ("pass", "fail", "skip"):
                selected[key] = event["Action"]
        counts = dict(Counter(selected.values()))
        print(mode, facts, counts, flush=True)
        records[mode] = dict(facts=facts, counts=counts, code=proc.returncode, results=selected,
                             log_sha256=digest(log.read_bytes()))
    passed = all(successful(r) for r in records.values())
    if passed and facts["GOOS"] == "linux":
        excluded = {name for name, state in selected.items() if state == "excluded by build"}
        require(excluded == {name for name, state in records["standalone"]["results"].items()
                             if state == "excluded by build"}, "build exclusions differ")
        cross_build(source, cases, excluded, env, out)
    (out / "tests.json").write_text(json.dumps(dict(passed=passed, runs=records, version=report["version"],
         selection=json.loads((source / "selection.json").read_text())["sha256"]), indent=2, sort_keys=True)+"\n")
    return passed


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--repo", type=Path)
    parser.add_argument("--snapshot", help="original working-tree commit in --repo")
    args = parser.parse_args()
    info = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    source = ROOT / "integrated"
    report = trace(info, source, args.repo, args.snapshot)
    args.out.mkdir(parents=True, exist_ok=False)
    (args.out / "lineage.json").write_text(json.dumps(report, indent=2, sort_keys=True)+"\n")
    print(report["counts"], flush=True)
    raise SystemExit(0 if exercise(source, report, args.out) else 1)
