"""Export or independently replay the Waterworks fuse regression and step-height sweep."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import inventory
import waterworks as ww

ORIGINAL = "testdata/scenarios/refgame/slice.json"
VARIANT = "testdata/lab/slice-without-fuse.json"
APPROACHES = (("stairs", "climb"), ("ledge_front", "stop"), ("ledge_side", "stop"))
VALUES = list(range(20, 56))
TIMEOUT = 600
COMMAND = "python3 -B plano-trogon/experiment.py --replay experiment.json"


def check(ok, message):
    if not ok:
        raise ValueError(message)


def state(value):
    check(isinstance(value, str) and re.fullmatch("[0-9a-f]{16}", value), "invalid state hash")
    return value


def number(value, low=0, high=65536):
    check(type(value) is int and low <= value <= high, "invalid tick, step or parameter")
    return value


def inputs(root):
    selection = ww.verify(root)
    game = root / "consumers/waterworks"
    return dict(selection_sha256=selection,
                suite_sha256=inventory.digest([ww.sha(root / "playtest/experiment/sweep.go"),
                                              ww.sha(game / "cmd/internal/traversal/traversal.go"),
                                              ww.sha(game / "cmd/internal/playtest/compare.go")]),
                baseline_sha256=ww.sha(game / ORIGINAL), variant_sha256=ww.sha(game / VARIANT))


def diagnosis(c, versions):
    # Deliberately project typed observations. In particular, never forward
    # failure strings, action labels, stdout, environment or arbitrary metadata.
    a, b = c["baseline"], c["variant"]
    check(a["scenario_hash"] == versions["baseline_sha256"] and b["scenario_hash"] == versions["variant_sha256"],
          "scenario bytes changed")
    check(a["seed"] == b["seed"] == 42 and not a.get("failure") and b.get("failure")
          and b["predicate"] == "pumps" and c["replayed_variant"] is True and c["incomplete_capture"] is False,
          "missing reproduced pump failure")
    first = number(c["first_changed_tick"], 1)
    check(c["matched_ticks"] == first - 1 and first < b["tick"], "invalid capture interval")
    changed = [v for v in c["window"] if v["tick"] == first]
    fields = [dict(field=key, expected=True, actual=False) for key in ("input.interact", "hall.carrying")]
    check(len(changed) == 1 and changed[0]["changes"] == fields, "missing interaction or fuse change")
    ctrl = c["control"]
    check(ctrl["matches_baseline_every_tick"] is True and ctrl["replaced_input_tick"] == first
          and ctrl["final_hash"] == a["hash"] and ctrl["restored_predicate"] == "pumps",
          "the one-input control did not restore the baseline")
    return dict(first_changed_tick=first, expected_hash=state(changed[0]["expected_hash"]),
                actual_hash=state(changed[0]["actual_hash"]), fields=fields,
                checkpoint=number(c["checkpoint_tick"], 0, first-1), failed_step=number(b["step"], 1),
                failed_tick=number(b["tick"]), predicate="pumps", failed_hash=state(b["hash"]),
                restored_hash=state(a["hash"]))


def sweep(result):
    check(result["parameter"] == "step_height_cm" and result["seed"] == 42 and result["runs"] == 216
          and (result["min_cm"], result["max_cm"]) == (20, 55), "unexpected sweep settings")
    approaches = []
    passing = set(VALUES)
    for (name, goal), route in zip(APPROACHES, result["routes"], strict=True):
        check((route["name"], route["goal"]) == (name, goal), "wrong approach order or goal")
        rows = []
        for value, sample in zip(VALUES, route["samples"], strict=True):
            action = sample["observed"]["action"]
            check(sample["value"] == value and action in ("climb", "stop", "incomplete"), "invalid sweep sample")
            if action != goal:
                passing.discard(value)
            rows.append(dict(cm=value, steps=number(sample["steps"], 1, 300), action=action, hash=state(sample["hash"])))
        approaches.append(dict(name=name, goal=goal, checkpoint=number(route["start_tick"]),
                               initial_hash=state(route["start_hash"]), samples=rows))
    return dict(parameter="step_height_cm", order=[VALUES, VALUES[::-1]], max_steps=300, runs=216,
                passing_cm=sorted(passing), approaches=approaches)


def measure(root, versions):
    game = root / "consumers/waterworks"
    env = dict(os.environ, GOWORK=str(game.parent / "go.work"), GOFLAGS="-buildvcs=false",
               CGO_ENABLED="0", GOENV="off", GOPROXY="off", GONOPROXY="none")

    def run(*args):
        p = subprocess.run(["go", "run", *args], cwd=game, env=env, timeout=TIMEOUT,
                           check=True, capture_output=True)
        return json.loads(p.stdout)

    c = run("./cmd/playtest", "-scenario", "slice", "-compare", VARIANT)
    failure = diagnosis(c, versions)
    result = run("./cmd/traversal", "-min", "20", "-max", "55", "-details")
    level = result["level_hash"]
    check(level == c["content_sha256"] and re.fullmatch("[0-9a-f]{64}", level), "different level data")
    check(inputs(root) == versions, "inputs changed while measuring")
    return dict(inputs=versions, level_sha256=level, seed=42, timeout_seconds_per_command=TIMEOUT,
                trace_limit=65536, failure=failure, sweep=sweep(result), replay=COMMAND)


def verify_report(expected, actual):
    # Compare the full canonical payload, including every terminal state.
    # The Go runner has already compared each intermediate step in reverse.
    check(inventory.digest(expected) == inventory.digest(actual), "experiment differs from the report")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--export", type=Path, metavar="DIRECTORY")
    mode.add_argument("--replay", type=Path, metavar="REPORT")
    args = parser.parse_args()
    expected = None
    if args.replay:
        with args.replay.open("rb") as f:
            data = f.read(131073)
        check(len(data) <= 131072, "oversized report")
        expected = json.loads(data)
        check(isinstance(expected, dict) and expected.get("replay") == COMMAND, "invalid experiment report")
    # A report is data only. Never evaluate commands, paths or limits from it.
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp) / "engine"
        subprocess.run([sys.executable, "-B", ww.ROOT / "plano-trogon/integrate.py", root],
                       stdout=subprocess.DEVNULL, check=True, timeout=TIMEOUT)
        ww.stage(root)
        versions = inputs(root)
        check(versions == inputs(ww.ROOT / "integrated"), "local and rebuilt selections differ")
        if expected is not None:
            check(expected.get("inputs") == versions, "input or suite digest changed")
        measured = measure(root, versions)
    if expected is not None:
        verify_report(expected, measured)
    else:
        args.export.mkdir(parents=True, exist_ok=True)
        with (args.export / "experiment.json").open("x") as f:
            json.dump(measured, f, indent=2, allow_nan=False)
            f.write("\n")
    print(json.dumps(dict(reproduced=expected is not None, sha256=inventory.digest(measured),
                          first=measured["failure"]["first_changed_tick"], failed=measured["failure"]["failed_tick"],
                          runs=measured["sweep"]["runs"], passing_cm=measured["sweep"]["passing_cm"])))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, TypeError, OSError, subprocess.SubprocessError) as err:
        sys.exit(f"experiment failed: {err}")
