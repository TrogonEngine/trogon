"""Exercise the SDK's own release gate in a clean offline checkout."""
import argparse
import json
from pathlib import Path
import platform
import subprocess
import tempfile
import time

import modules
import sdk_bundle

STEPS = ("versions", "upstream", "gofmt", "vet", "god3lint", "cross-build", "generate-drift",
         "dependencies", "scenefmt", "assetcheck", "minimal-project", "test", "test-plugins",
         "test-agentapi", "race")
COMMAND = ["bash", "tools/check.sh", "-race", "-short"]
AGENT_PACKAGES = ("agents/agentapi", "agents/cmd/mcp-bridge", "trogon/cmd/internal/integration", "trogon/headless")


def assess(lines, exit_code, drift):
    steps = []
    failures = []
    passed = {}
    for line in lines:
        if line.startswith("== "):
            steps.append(line[3:])
            passed[steps[-1]] = []
        elif line.startswith(("FAILED:", "--- FAIL:", "WARNING: DATA RACE", "FAIL\t")):
            failures.append(line)
        elif steps and line.startswith("ok "):
            fields = line.split()
            if len(fields) >= 3 and fields[2].endswith("s"):
                passed[steps[-1]].append(fields[1])
    if tuple(steps) != STEPS:
        failures.append(f"required steps differ, expected {list(STEPS)}, observed {steps}")
    for name in ("test-agentapi", "race"):
        for package in AGENT_PACKAGES:
            # The SDK runs the two Trogon packages once in ./... and once
            # with agentapi enabled in the same race section.
            required = 2 if name == "race" and package.startswith("trogon/") else 1
            if passed.get(name, []).count(modules.ORG+package) < required:
                failures.append(f"{name}: missing pass for {package} (expected {required})")
    return dict(steps=steps, failures=failures, passed=exit_code == 0 and not drift and not failures
                and lines[-1:] == ["all checks passed"])


def verify(stage, out):
    modules.verify(stage)
    run = json.loads((out/"result.json").read_text())
    log = out/"check.log"
    modules.require(run["selection"] == modules.digest(stage/"source.json") and run["log"] == modules.digest(log)
                    and run["command"] == COMMAND and run["workspace"] == "off", "stale SDK report or log")
    observed = assess(log.read_text(errors="replace").splitlines(), run["exit"], run["drift"])
    modules.require(all(run[key] == value for key, value in observed.items()), "SDK result differs from log")
    return observed["passed"]


def check(stage, out):
    modules.verify(stage)
    env, mirror = modules.toolchain()
    out.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory() as work:
        root = Path(work)
        env = modules.isolated(env, root/"cache", stage/"proxy", mirror)
        sdk = sdk_bundle.fixture(root, stage, env)
        run = dict(selection=modules.digest(stage/"source.json"), machine=platform.platform(),
                   revision=modules.run(sdk, env, "git", "rev-parse", "HEAD").strip(),
                   go=modules.run(sdk, env, "go", "version").strip(),
                   command=COMMAND, workspace="off")
        started = time.monotonic()
        log = out/"check.log"
        with log.open("xb") as stream:
            result = subprocess.run(run["command"], cwd=sdk, env=env, stdout=stream, stderr=subprocess.STDOUT)
        text = log.read_text(errors="replace").splitlines()
        changed = modules.run(sdk, env, "git", "status", "--porcelain").splitlines()
        run.update(seconds=round(time.monotonic()-started, 3), exit=result.returncode, log=modules.digest(log),
                   drift=changed, **assess(text, result.returncode, changed))
        modules.dump(out/"result.json", run)
        return run["passed"]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    action = verify if args.verify else check
    raise SystemExit(0 if action(args.stage.resolve(), args.out.resolve()) else 1)
