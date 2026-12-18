"""Reconstruct Waterworks twice and compare the nightly corpus and diagnostics."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

import waterworks as ww

ROUTE = "testdata/lab/slice-without-fuse.json"
FAILURE = "failure.json"
LIMIT = 600


def trial(out, selection, prior=None):
    out.mkdir()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp) / "engine"
        subprocess.run([sys.executable, "-B", ww.ROOT / "plano-trogon/integrate.py", root], check=True)
        if ww.stage(root) != selection:
            raise ValueError("different consumer selection")
        work = root / "consumers"
        game = work / "waterworks"
        shutil.copyfile(work / "selection.json", out / "selection.json")
        scratch = Path(tmp) / "empty"
        scratch.mkdir()
        env = dict(os.environ, GOENV="off", GOFLAGS="-buildvcs=false", GOWORK=str(work / "go.work"),
                   CGO_ENABLED="0", GOPROXY="off", GONOPROXY="none", TMPDIR=str(scratch),
                   GOD3_GFX_BACKEND="software")
        binary = Path(tmp) / "playtest"
        commands = []

        def run(label, *args, expected=0):
            cmd = [str(x) for x in args]
            print(out.name, label, flush=True)
            p = subprocess.run(cmd, cwd=game, env=env, capture_output=True, timeout=LIMIT)
            (out / label).write_bytes(p.stdout)
            if p.stderr:
                (out / (label+".stderr")).write_bytes(p.stderr)
            commands.append(dict(argv=[x.replace(str(binary), "./playtest") for x in cmd],
                                 output=label, expected=expected, exit=p.returncode))
            (out / "commands.json").write_text(json.dumps(commands, indent=2)+"\n")
            if p.returncode != expected:
                raise ValueError(f"{label}: exit {p.returncode}, expected {expected}")
            return p.stdout

        run("build.log", "go", "build", "-o", binary, "./cmd/playtest")
        run("commands.log", "go", "build", "-tags", "dev", "./cmd/...")
        suite = run("suite.jsonl", binary, "-check-faults")
        cases = [json.loads(line) for line in suite.splitlines()]
        files = sorted((game / "testdata/scenarios/refgame").glob("*.json"))
        if not files or [c["name"] for c in cases] != [f.stem for f in files]:
            raise ValueError("missing or reordered cases")
        for c, f in zip(cases, files):
            if c.get("failure") or not c["hash"] or c["scenario_hash"] != ww.sha(f):
                raise ValueError("unverified route "+c["name"])
        compare = json.loads(run("compare.json", binary, "-scenario", "slice", "-compare", ROUTE))
        if (compare["first_changed_tick"] != 529 or compare["variant"]["tick"] != 729
                or compare["variant"]["predicate"] != "pumps" or not compare["replayed_variant"]
                or compare["incomplete_capture"] or not compare["control"]["matches_baseline_every_tick"]
                or compare["control"]["restored_predicate"] != "pumps"
                or compare["window"][3]["changes"] != [
                    dict(field="input.interact", expected=True, actual=False),
                    dict(field="hall.carrying", expected=True, actual=False)]):
            raise ValueError("fuse diagnosis changed")
        patrol = json.loads(run("patrol.json", binary, "-patrol-door"))
        if not patrol["replayed"] or patrol.get("failure"):
            raise ValueError("patrol was not replayed")
        if prior is None:
            run("fault.json", binary, "-scenario", "slice", "-fault", "-report", FAILURE, expected=1)
            shutil.move(game / FAILURE, out / FAILURE)
            if json.loads((out / FAILURE).read_bytes())["case"] != json.loads((out / "fault.json").read_bytes()):
                raise ValueError("failure was not recorded")
        else:
            shutil.copyfile(prior / FAILURE, game / FAILURE)
            replay = json.loads(run("reproduced.json", binary, "-reproduce", FAILURE))
            (game / FAILURE).unlink()
            if (not replay["reproduced"] or replay.get("build_differences")
                    or replay["case"] != json.loads((prior / "fault.json").read_bytes())):
                raise ValueError("independent reproduction failed")
        mutations = run("mutations.log", "go", "test", "-count=1", "-timeout=9m", "-v",
                        "./game/session", "-run", "^TestEveryScenarioMutationFails$")
        failures = {}
        active = None
        for line in mutations.decode().splitlines():
            if line.startswith("=== RUN   "):
                active = line.split()[-1]
            if m := re.search(r": (\S+) failed at tick (\d+): (.+)", line):
                if active in failures or not active:
                    raise ValueError("ambiguous mutation result")
                failures[active] = dict(predicate=m[1], tick=int(m[2]), reason=m[3])
        required = set()
        for f in files:
            mutation = json.loads(f.read_text())["mutation"]
            for hook in [mutation["hook"], *mutation.get("also", [])]:
                required.add("TestEveryScenarioMutationFails/"+f.name+"/"+hook)
        if set(failures) != required:
            raise ValueError(f"mutation coverage differs: {set(failures) ^ required}")
        (out / "mutations.json").write_text(json.dumps(failures, indent=2)+"\n")
        if ww.verify(root) != selection:
            raise ValueError("test changed inputs")
        return dict(cases=len(cases), mutations=len(required), timeout_seconds=LIMIT,
                    seed_order=[(c["name"], c["seed"]) for c in cases])


def check(out):
    selection = ww.verify(ww.ROOT / "integrated")
    out.mkdir(parents=True, exist_ok=False)
    first, second = out / "first", out / "second"
    a = trial(first, selection)
    b = trial(second, selection, first)
    if a != b:
        raise ValueError("different suite configuration")
    digests = {}
    for name in ("suite.jsonl", "compare.json", "patrol.json", "mutations.json", "selection.json"):
        if (first / name).read_bytes() != (second / name).read_bytes():
            raise ValueError(f"independent results differ in {name}")
        digests[name] = ww.sha(first / name)
    if ww.verify(ww.ROOT / "integrated") != selection:
        raise ValueError("source changed during verification")
    report = dict(selection=selection, **a, matched_sha256=digests, reproduced=True)
    (out / "result.json").write_text(json.dumps(report, indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    check(parser.parse_args().out.resolve())
