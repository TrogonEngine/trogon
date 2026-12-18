"""Test the carried fork behavior against both dependency selections. Never change pins."""
import argparse
import json
import os
from pathlib import Path
import subprocess

import integrate

# One or more concrete witnesses for each carried row. A passing witness
# says nothing about whether a fork can be removed.
TESTS = {
    "U1": {"ui/desktop": "TestRendererLoadKeepsHostContent"},
    "U2": {"ui/app": "TestHandleEvent_ReportsConsumed"},
    "U3": {"ui/app": "TestRecordBoundary_NestedBoundaryOrigin", "ui/core/gpuview": "TestContextScale"},
    "U9": {"ui/offscreen": "TestRenderText_PaintsWithinItsMeasuredSize"},
    "U10": {"ui/offscreen": "TestThemeFamilyIsPainted"},
    "U12": {"ui/app": "TestWindow_DirectionalNavigation"},
    "U16": {"ui/app": "TestWithClock_FrameAndEventTime"},
    "U11a": {"ui/core/splitview": "TestDivider_SlopStartsDrag"},
    "U14b": {"ui/core/textfield": "TestUndo_StepsBackAndForward"},
    "U7a": {"ui/core/textfield": "TestIME_CJKPreeditThenCommitIsOneEdit", "ui/app": "TestIMEBridge_RoutesPlatformEvents"},
    "U7b": {"platform/internal/platform": "TestWaylandWindowIMEController"},
    "U5-fix": {"canvas/text": "TestGlyphMaskAtlas_RemembersEmptyGlyphs"},
    "U19": {"platform/internal/platform": "TestKeyLabels"},
}
# A filed or draft upstream row can already have a local implementation.
ADDITIONAL = {
    "U13a": {"ui/core/slider": "TestCommitDrag", "ui/core/textfield": "TestCommitBoundaries"},
    "U22": {"gpu/internal/hal/vulkan": "TestLocalHeapBudget"},
    "U8": {"text/shape": "TestArabicShaping"},
    "caret": {"ui/internal/render": "TestCaretOffsetsVisualOrder", "text/shape": "TestMixedDirection"},
}
PREFIX = "github.com/trogonengine/"


def audit(source, out, x11):
    manifest = integrate.ROOT / "output/integration/E02/air.json"
    signature = integrate.verify(source, json.loads(manifest.read_text()))
    sdk = source / "trogon"
    calendar = (sdk / "docs/upstream/README.md").read_text()
    rows = {}
    for line in calendar.splitlines():
        if line.startswith("| U"):
            key, milestone, state = [field.strip() for field in line.split("|")[1:4]]
            rows[key] = dict(state=state, milestone=milestone)
    if {key for key, row in rows.items() if row["state"] == "carried"} != TESTS.keys():
        raise ValueError("reconcile the list of carried fixes")
    out.mkdir(parents=True, exist_ok=False)
    report = dict(selection=signature, calendar=rows, configurations={})
    complete = True
    for mode in ("standalone", "combined"):
        env = dict(os.environ, GOWORK="off" if mode == "standalone" else str(source / "go.work"),
                   GOPROXY="off", GONOPROXY="none", GOENV="off", GOFLAGS="-buildvcs=false", CGO_ENABLED="0")
        modules = ["ui", "platform", "canvas", "gpu", "text"]
        selected = subprocess.check_output(["go", "list", "-m", "-f", "{{.Path}} {{if .Main}}workspace{{else}}{{.Version}}{{end}}",
                                           *[PREFIX + m for m in modules]], cwd=sdk, env=env, text=True)
        versions = dict(line.split() for line in selected.splitlines())
        patch = "tools/forks/wgpu/patches/0001-metal-delete-block-pointer-entries.patch"
        if versions[PREFIX+"gpu"] == "workspace":
            # The published pin does not include the integration changes.
            # Check the real selected source, without applying the patch.
            folder = subprocess.check_output(["go","list","-m","-f","{{.Dir}}",PREFIX+"gpu"],
                                             cwd=sdk, env=env, text=True).strip()
            if Path(folder) != source/"gpu":
                raise ValueError("unexpected workspace GPU")
            metal = subprocess.run(["patch","--dry-run","-R","-f","--fuzz=0","-p1","-i",sdk/patch],
                                   cwd=folder, env=env, stdout=subprocess.PIPE, text=True)
            status = "UPSTREAM" if metal.returncode == 0 else "CONFLICT"
        else:
            metal = subprocess.run(["bash", "tools/forks/patchstatus.sh", PREFIX+"gpu", versions[PREFIX+"gpu"], patch],
                                   cwd=sdk, env=env, stdout=subprocess.PIPE, text=True)
            status = metal.stdout.split()[0]
        results = {}
        report["configurations"][mode] = dict(versions=versions, metal_patch=status, results=results)
        complete &= metal.returncode == 0
        for private in (False, True):
            if private and not x11:
                results["U19"] = {"status": "requires private X11 display"}
                complete = False
                continue
            cases = {key: tests for key, tests in (TESTS | ADDITIONAL).items() if (key == "U19") == private}
            pairs = {(PREFIX + m, name) for tests in cases.values() for m, name in tests.items()}
            command = ["go", "test", "-mod=readonly", "-count=1", "-json", "-run",
                       "^(" + "|".join(sorted(n for m, n in pairs)) + ")$", *sorted({m for m, n in pairs})]
            if private:
                command = ["env", "-u", "WAYLAND_DISPLAY", "-u", "WAYLAND_SOCKET", "GOGPU_TEST_KEY_LABELS=us",
                           "xvfb-run", "-a", *command]
            log = out / (mode + ("-x11" if private else "") + ".jsonl")
            with log.open("xb") as stream:
                proc = subprocess.run(command, cwd=sdk, env=env, stdout=stream)
            passes = set()
            for line in log.read_text().splitlines():
                event = json.loads(line)
                if event["Action"] == "pass" and "Test" in event:
                    passes.add((event["Package"], event["Test"]))
            for key, tests in cases.items():
                passed = all((PREFIX+m, name) in passes for m, name in tests.items())
                results[key] = dict(tests=tests, status="passed" if passed else "missing or failed")
            complete &= proc.returncode == 0 and pairs <= passes
    report["all_witnesses_passed"] = complete
    (out / "audit.json").write_text(json.dumps(report, indent=2, sort_keys=True) + "\n")
    return complete


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--x11", action="store_true", help="test layout switching only in private Xvfb")
    args = parser.parse_args()
    raise SystemExit(0 if audit(integrate.ROOT / "integrated", args.out, args.x11) else 1)
