"""Run regression tests on both sides of historical fork changes, offline."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

import integrate
from forks import TESTS

ROOT = integrate.ROOT
# Commit which introduced each witness and (if different) the implementation.
# U13a was filed and is also present locally.
CASES = {
    "caret": ("ui", "2205b0d", "internal/render", "caret_test.go"),
    "U22": ("gpu", "1dfbe8a5", "internal/hal/vulkan", "memory_budget_test.go"),
    "U1": ("ui", "0c9a833", "desktop", "renderer_test.go"),
    "U2": ("ui", "6402e6f", "app", "consumed_test.go"),
    "U3-origin": ("ui", "a219a5e", "app", "screen_origin_test.go"),
    "U3-size": ("ui", "74877f8", "core/gpuview", "size_test.go"),
    "U9": ("ui", "37a7d8d", "offscreen", "renderer_test.go"),
    "U10": ("ui", "d1d8c67", "offscreen", "textfonts_test.go"),
    "U12": ("ui", "d738076", "app", "directional_focus_test.go"),
    "U16": ("ui", "d5bbceb", "app", "clock_test.go"),
    "U11a": ("ui", "d5c2ecb", "core/splitview", "hittest_test.go"),
    "U14b": ("ui", "18c8d5e", "core/textfield", "undo_test.go"),
    "U7a-field": ("ui", "7583fa3", "core/textfield", "ime_test.go"),
    "U7a-route": ("ui", "7583fa3", "app", "ime_bridge_test.go"),
    "U7b": ("platform", "0b65157", "internal/platform", "ime_wayland_linux_test.go"),
    "U5-fix": ("canvas", "199d1b9", "text", "glyph_mask_atlas_empty_test.go"),
    "U19": ("platform", "130a4fc", "internal/platform", "keylabels_linux_test.go"),
    "U13a-slider": ("ui", "608e6f4", "core/slider", "commit_test.go"),
    "U13a-text": ("ui", "1428762", "core/textfield", "commit_test.go"),
}
EXTRA = {"caret":"TestCaretOffsetsVisualOrder", "U22":"TestLocalHeapBudget", "U13a-slider":"TestCommitDrag", "U13a-text":"TestCommitBoundaries"}


def read(repo, *args):
    return subprocess.check_output(["git", "--no-replace-objects", "-C", repo, *args],
                                   env=dict(os.environ, GIT_NO_LAZY_FETCH="1", GIT_OPTIONAL_LOCKS="0"))


def key(case):
    return case if case in TESTS else case.split("-")[0]


def witness(case):
    module, _, package, _ = CASES[case]
    return EXTRA[case] if case in EXTRA else TESTS[key(case)][module + "/" + package]


# The introduced API may be the feature itself. Verify its precise diagnostic
# so missing toolchains and unrelated compiler errors can never count.
MISSING = {
    "U22": "undefined: localHeapBudget",
    "U1": "undefined: Target", "U2": "HandleEvent(keyPress(event.KeyA)) (no value) used as value",
    "U3-size": "undefined: OnResize", "U10": "undefined: render.RegisterFontFamily",
    "U12": "SetDirectionalNavigation undefined", "U16": "undefined: WithClock",
    "U14b": "GrabsKey undefined", "U7a-field": "undefined: event.IMEEvent",
    "U7a-route": "IMEInput undefined", "U7b": "SetIMEEnabled undefined",
    "U19": "undefined: KeyLabeler", "U13a-slider": "undefined: slider.OnCommit",
    "U13a-text": "undefined: textfield.OnCommit",
}


def result(log, test, code, missing=None):
    # Compilation failure is never counted as a behavioural failure.
    actions = []
    for line in log.splitlines():
        if not line.startswith(b"{"):
            continue
        event = json.loads(line)
        if event.get("Test") == test:
            actions.append(event["Action"])
    if code == 0 and "run" in actions and "pass" in actions and not {"fail", "skip"}.intersection(actions):
        return "pass"
    if code != 0 and "run" in actions and "fail" in actions:
        return "assertion failed"
    if code != 0 and b"build-fail" in log:
        if missing and missing.encode() in log:
            return "API absent"
        return "build failed"
    return "inconclusive"


def run_case(case, out):
    module, rev, package, filename = CASES[case]
    test = witness(case)
    repo = ROOT / ("no-replace-branches" if module == "canvas" else "no-replace") / module
    test_path = package + "/" + filename
    test_rev = "6d6c5d3" if case == "U19" else rev
    example = read(repo, "show", test_rev + ":" + test_path)
    if ("func " + test + "(").encode() not in example:
        raise ValueError(f"no {test} in {test_rev}:{test_path}")
    entry = dict(test=test, file=test_path, module=module, witness=read(repo,"rev-parse",test_rev).decode().strip(),
                 sha256=hashlib.sha256(example).hexdigest())
    env = dict(os.environ, GOFLAGS="-buildvcs=false", CGO_ENABLED="0", GOWORK="off", GOPROXY="off",
               GONOPROXY="none", GOENV="off", GOD3_GFX_BACKEND="software")
    for name in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS"):
        env.pop(name, None)
    command = ["go", "test", "-mod=readonly", "-timeout=40s", "-count=1", "-json", "-run", "^"+test+"$", "./"+package]
    if case == "U19":
        env["GOGPU_TEST_KEY_LABELS"] = "us"
        command = ["xvfb-run", "-a", "-s", "-screen 0 1024x768x24 -nolisten tcp", *command]
    for phase, target in (("before",rev+"^"),("after",rev)):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            commit = read(repo, "rev-parse", target).decode().strip()
            subprocess.run(["tar", "-x", "-C", folder], input=read(repo, "archive", commit), check=True)
            (folder / test_path).write_bytes(example)
            # The old pseudo-version predates the v0.1.0-alpha.1 retag. The
            # original commit survives locally even on an empty proxy.
            canvas = "ffebc86343c3"
            if module == "ui" and ("-"+canvas) in (folder/"go.mod").read_text():
                checkout = folder / ".historic-canvas"
                checkout.mkdir()
                history = ROOT/"no-replace/canvas"
                entry["canvas"] = read(history,"rev-parse",canvas).decode().strip()
                subprocess.run(["tar", "-x", "-C", checkout], input=read(history, "archive", canvas), check=True)
                subprocess.run(["go","mod","edit","-replace=github.com/trogonengine/canvas=./.historic-canvas"],
                               cwd=folder, env=env, check=True)
            log = out / (case + "-" + phase + ".jsonl")
            with log.open("xb") as stream:
                p = subprocess.run(command, cwd=folder, env=env, stdout=stream, stderr=subprocess.STDOUT, timeout=120)
            data = log.read_bytes()
            entry[phase] = dict(commit=commit, code=p.returncode, outcome=result(data, test, p.returncode, MISSING.get(case)),
                                log_sha256=hashlib.sha256(data).hexdigest())
    return entry


def run(out, chosen, omitted=()):
    out.mkdir(parents=True, exist_ok=False)
    report = {case: dict(error="requires private X11 display") for case in omitted}
    for case in chosen:
        try:
            r = run_case(case, out)
            print(case, r["before"]["outcome"], r["after"]["outcome"], flush=True)
        except (ValueError, OSError, subprocess.SubprocessError) as err:
            r = dict(error=str(err))
            print(case, err, flush=True)
        report[case] = r
        (out/"pairs.json").write_text(json.dumps(report, indent=2, sort_keys=True)+"\n")
    return all(row.get("after", {}).get("outcome") == "pass" and
               row.get("before", {}).get("outcome") == ("API absent" if case in MISSING else "assertion failed")
               for case, row in report.items())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--case", action="append", choices=CASES)
    parser.add_argument("--x11", action="store_true", help="include layout switching on private Xvfb")
    args = parser.parse_args()
    selected = args.case or list(CASES)
    omitted = []
    if "U19" in selected and not args.x11:
        if args.case:
            parser.error("U19 requires --x11")
        print("U19 requires --x11 with a private X11 display. Audit incomplete.")
        omitted.append("U19")
        selected.remove("U19")
    raise SystemExit(0 if run(args.out, selected, omitted) else 1)
