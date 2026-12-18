"""Replay both recorded proposal adapters against healthy and faulty Lamps offline."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

import integrate

ROOT = integrate.ROOT
STAGE = ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/suggestions/variant_test.go"
MODULE = "github.com/trogonengine/agents"


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def files(root):
    return {str(p.relative_to(root)): digest(p) for p in sorted(root.rglob("*")) if p.is_file()}


def run(out):
    out.mkdir(exist_ok=False, parents=True)
    info = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    identity = integrate.verify(STAGE, info)
    env = dict(os.environ, GOWORK=str(STAGE / "go.work"), CGO_ENABLED="0", GOPROXY="off",
               GOENV="off", GOFLAGS="-buildvcs=false", GOMAXPROCS="4")
    module = json.loads(subprocess.check_output(["go", "list", "-m", "-json", MODULE],
                                               cwd=STAGE, env=env))
    source = Path(module["Dir"]) / "proposal"
    inputs = files(source)
    if inputs != files(ROOT / "agents/proposal"):
        raise ValueError("review local changes to the proposal package before testing")
    with tempfile.TemporaryDirectory() as tmp:
        stage = Path(tmp) / "stage"
        shutil.copytree(STAGE, stage)
        env["GOWORK"] = str(stage / "go.work")
        # Keep the SDK's graph, including its local playtest implementation.
        package = stage / "trogon/fixture/proposal"
        shutil.copytree(source, package)
        package.chmod(0o700)
        probe = package / "variant_test.go"
        if probe.exists():
            raise ValueError("probe name already present")
        shutil.copyfile(PROBE, probe)
        before = files(package)
        log = out / "adapters.log"
        with log.open("xb") as stream:
            subprocess.run(["go", "test", "-v", "-count=1", "-timeout=60s", "./trogon/fixture/proposal"],
                           env=env, cwd=stage, stdout=stream, stderr=subprocess.STDOUT, check=True)
        if files(package) != before or files(source) != inputs or digest(PROBE) != before[probe.name]:
            raise ValueError("changed source, fixture or new file in the project")
    text = log.read_text()
    for test in ("TestRecordedSuggestions", "TestLampsCatalogMatchesRegistry", "TestPreviewThenRunApproved",
                 "TestSuggestionIsInert", "TestNoNetworkImports", "TestRejectInvalidSuggestion",
                 "TestSuggestRequest", "TestSuggestUnavailable", "TestApprovedLampsRegression/codex",
                 "TestApprovedLampsRegression/claude"):
        if text.count(f"--- PASS: {test} ") != 1:
            raise ValueError(f"missing test {test}")
    count = text.count("--- PASS: TestRecordedSuggestions/")
    if count != 20 or "--- SKIP:" in text or identity != integrate.verify(STAGE, info):
        raise ValueError("missing recorded replies, skipped tests or changed inputs")
    result = dict(selection=identity, module=module["Version"], probe=digest(PROBE),
                  files=inputs, log=digest(log), recorded=count, simulated_approval=True)
    (out / "result.json").write_text(json.dumps(result, indent=2, sort_keys=True)+"\n")
    print("Passed", count, "recordings and both faulty toggle controls")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
