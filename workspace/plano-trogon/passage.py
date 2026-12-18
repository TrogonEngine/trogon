"""Exercise stacked terrain in a physics fixture, without changing the selected module."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile

import integrate


def run(race):
    stage = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(stage, info)
    print("Selection", signature, flush=True)
    source = Path(__file__).resolve().parent / "probes/passage/passage_test.go"
    target = stage / "physics/stacked_passage_test.go"
    if target.exists():
        raise ValueError("overlay would replace a checked-in test")
    env = dict(os.environ, GOENV="off", CGO_ENABLED="1" if race else "0",
               GOPROXY="off", GOFLAGS="-buildvcs=false", GOWORK=str(stage / "go.work"))
    with tempfile.TemporaryDirectory() as tmp:
        overlay = Path(tmp) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(target): str(source)}}))
        cmd = ["go", "test", "-overlay", overlay, "-count=1", "-v"]
        if race:
            cmd.append("-race")
        result = subprocess.run(cmd + ["-run", "^TestStackedPassage$", "./physics"],
                                cwd=stage, env=env, timeout=240, stdout=subprocess.PIPE, text=True)
        print(result.stdout, end="")
        result.check_returncode()
        for case in ["roof", "bridge", "interior"]:
            if f"--- PASS: TestStackedPassage/{case} " not in result.stdout:
                raise ValueError(f"missing passage result for {case}")
    if integrate.verify(stage, info) != signature:
        raise ValueError("selection changed during passage test")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--race", action="store_true")
    run(parser.parse_args().race)
