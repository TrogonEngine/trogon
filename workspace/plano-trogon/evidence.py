"""Fail closed on stale, omitted or failed module checks. Report skips separately."""
import argparse
import json
from pathlib import Path

import integrate
import modules
import validate


def inspect(folder, mode, signature, full=False):
    report = json.loads((folder / "report.json").read_text())
    if report["selection"] != signature:
        raise ValueError("report is for a different source selection")
    if report.get("runners") != validate.runner_hashes():
        raise ValueError("report is for a different validation runner")
    if report["mode"] != mode or report["full"] != full or report["tags"] != []:
        raise ValueError("wrong validation configuration")
    expected_work = "go.work" if mode == "combined" else "off"
    if report["environment"]["GOWORK"] != expected_work:
        raise ValueError(f"{mode}: expected GOWORK={expected_work}")
    expected = validate.members(mode)
    names = [g["module"] for g in report["groups"]]
    if names != list(expected):
        raise ValueError(f"missing, duplicate or out-of-order module: expected {expected}, found {names}")
    results = {}
    for group in report["groups"]:
        module = group["module"]
        if module == "gpu" and group.get("environment", {}).get("__GL_SHADER_DISK_CACHE") != "0":
            raise ValueError("gpu: expected NVIDIA shader disk cache disabled")
        prefix = module.replace("/", "-") + "-"
        required = {prefix + label: ["go", *args] for label, args in validate.commands(mode, full).items()}
        actual = [s["name"] for s in group["steps"]]
        if actual != list(required):
            raise ValueError(f"{module}: incomplete or duplicate steps, expected {list(required)}, got {actual}")
        results[module] = checks = {}
        for step in group["steps"]:
            label = step["name"]
            if step["command"] != required[label]:
                raise ValueError(f"{label}: different command")
            log = folder / (label + ".log")
            if not log.is_file():
                raise ValueError(f"{label}: missing log")
            if step.get("sha256") != modules.digest(log):
                raise ValueError(f"{label}: log differs from recorded SHA-256")
            check = {"passed": step["passed"] is True and step["code"] == 0, "seconds": step["seconds"]}
            if label.endswith("-test"):
                observed = validate.events(log)
                if any(step[key] != value for key, value in observed.items()):
                    raise ValueError(f"{label}: report differs from test log")
                check.update(passed_count=observed["passed_count"], failed=observed["failed"],
                             skipped=len(observed["skipped"]), incomplete=observed["incomplete"])
                check["passed"] &= validate.tests_passed(observed)
            checks[label] = check
        if "drift" in group:
            checks[prefix+"drift"] = {"passed": False, "reason": group["drift"]}
    failed = [name for checks in results.values() for name, item in checks.items() if not item["passed"]]
    return dict(passed=report["passed"] is True and not failed, failed=failed, results=results)


def audit(root, signature, full=False):
    modes = {}
    for mode in ("combined", "standalone"):
        try:
            modes[mode] = inspect(root / mode, mode, signature, full)
            modes[mode]["status"] = "passed" if modes[mode]["passed"] else "failed"
        except (OSError, KeyError, TypeError, ValueError) as exc:
            if not (root / mode / "report.json").is_file():
                status = "missing"
            else:
                status = "invalid"
            modes[mode] = {"passed": False, "status": status, "error": str(exc)}
    return {"selection": signature, "full": full, "modes": modes,
            "passed": all(item["passed"] for item in modes.values())}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("reports", type=Path)
    parser.add_argument("--source", type=Path, default=integrate.ROOT / "integrated")
    parser.add_argument("--full", action="store_true")
    parser.add_argument("--packaged", action="store_true", help="audit packaged reports using a modules.py stage as --source")
    args = parser.parse_args()
    try:
        if args.packaged:
            modules.verify(args.source.resolve())
            signature = modules.digest(args.source/"source.json")
            result = inspect(args.reports, "packaged", signature, args.full)
            result["selection"] = signature
        else:
            manifest = integrate.ROOT / "output/integration/E02/air.json"
            signature = integrate.verify(args.source.resolve(), json.loads(manifest.read_text()))
            result = audit(args.reports, signature, args.full)
    except (OSError, KeyError, TypeError, ValueError) as exc:
        result = {"passed": False, "status": "invalid", "error": str(exc)}
    print(json.dumps(result, indent=2, sort_keys=True))
    raise SystemExit(0 if result["passed"] else 1)
