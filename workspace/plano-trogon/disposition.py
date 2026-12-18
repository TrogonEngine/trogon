"""Trace every local input to the staged tree or the reason it stays separate."""
import argparse
from collections import Counter
import json
from pathlib import Path

import integrate
import inventory
import waterworks
import platform_lineage

ROOT = integrate.ROOT
OUTPUT = ROOT / "output/integration/combined"


def classify(src, name, record, target, current):
    if record["kind"] in ("ignored", "executable"):
        return "artifact", "Local build or ignored output"
    if src == "effects":
        return "documentation", "Retain the upstream module README with its dependency pin"
    if record["kind"] == "deleted":
        if current is None:
            return "deleted", "Deleted in the candidate"
        return "review", "The other tree still supplies this file"
    if current and all(record[k] == current[k] for k in ("sha256", "mode")):
        return "identical", "Byte and mode match"
    if src == "waterworks":
        if target == "consumers/waterworks":
            return "review", "Consumer input differs from the original edit"
        return "pending", "Build the separate Waterworks consumer workspace to check these edits"
    if src == "m11-m12/editor" and current:
        return "merged", "Studio editing changes in studio.patch, including A01, A08, A12 and B03"
    if name == "README.md" or (src == "trogon" and name.startswith("docs/")):
        return "documentation", "Use the selected module documentation and current API names"
    if src == "editor-src":
        return "superseded", "Studio extension moved upstream. Check extension and distribute tests"
    if src == "trogon":
        return "superseded", "Selected SDK contains process plugins, SQLite cleanup and host shutdown tests"
    if src == "navigation" and name == "grid.go":
        return "superseded", "Typed heap is now in navigation/search.go"
    if src == "m11-m12/render" and name == "internal/gpupolicy/limits.go" and current:
        return "merged", "Separate graphics limit adapters from feature constants"
    if src == "m13-m16/check" and name == "main.go":
        return "merged", "Run the integration regressions in the combined gate"
    if src == "m13-m16/trogon" and name == "docs/roadmap.md" and current:
        if record["sha256"] == "3b56bf07f2df1adf5cfef928456f3da19d6c11680eed9bdd1b034a5c2b48b55a":
            if current["sha256"] == "eecebdcb8ec110066f0ce5b7724852b20a12e4f12137b2529f691b4d22a94fea":
                return "merged", "Retain the roadmap and update M9 pedestrian retry and queue behavior"
            if current["sha256"] == "fb9337d0b09bb0122bc9fa73ff4fcd6ffd75e72208e35de353d1b6540029afd7":
                return "merged", "Retain all 58 outcomes, add Studio settings and update M9 pedestrian queues"
    if src == "m13-m16/trogon" and name == "headless/child/child_linux.go" and current:
        if current["sha256"] == "10f786e8c45d21e418f6dd9b21164a3921380065eb53de74a820256d5791f1fe":
            return "merged", "Share procfs RSS and high-water parsing with plugin monitors in internal/procmem"
    if src == "m13-m16/trogon" and (name.startswith("cmd/assetbake/") or name.startswith("tools/assetcheck/")):
        return "merged", "SDK release preflight"
    if target in (*integrate.DEPENDENCIES, "render") and current:
        return "merged", "Reconciled against selected module in engine.patch"
    return "review", "No matching destination established"


def unresolved(info, records):
    expected = {f"{src}/{name}" for src, module in info["modules"].items()
                for name, item in module["files"].items() if item["state"] != "  "}
    seen = Counter(row["source"] for row in records)
    issues = sorted(expected - seen.keys())
    issues.extend(name for name, count in seen.items() if name not in expected or count != 1)
    for row in records:
        if row["status"] in ("identical", "merged"):
            if not row["destination"] or not row["output"]:
                issues.append(row["source"])
        elif row["status"] not in ("artifact", "documentation", "deleted", "superseded") or not row["reason"]:
            issues.append(row["source"])
    return sorted(set(issues))


def trace(info, out, platform_repo=None, platform_snapshot=None):
    selection = integrate.verify(out, info)
    modules = {name: inventory.module_files(out, Path(name), set())["files"]
               for name in (*integrate.MEMBERS.values(), *integrate.DEPENDENCIES)}
    consumer = "consumers/waterworks"
    if (out / "consumers").exists():
        waterworks.verify(out)
        modules[consumer] = inventory.module_files(out, Path(consumer), set())["files"]
    platform = platform_lineage.trace(info, out, platform_repo, platform_snapshot)
    records = []
    for src, item in sorted(info["modules"].items()):
        target = integrate.MEMBERS.get(src, src)
        if src == "waterworks" and consumer in modules:
            target = consumer
        for name, f in sorted(item["files"].items()):
            if f["state"] == "  ":
                continue
            if src == "gogpu":
                row = platform["files"][name]
                status = {"evolved": "merged", "relocated": "merged"}.get(row["state"], row["state"])
                records.append(dict(source=f"{src}/{name}", state=f["state"], input=row["input"],
                                    destination=(f"platform/{name}" if platform.get("local")
                                                 else f"{platform['module']}@{platform['version']}/{name}"),
                                    output=row["output"], status=status, reason=row["reason"],
                                    ancestor=row["ancestor"], revision=platform["revision"]))
                continue
            dest = name
            if src == "m11-m12/render" and name == "internal/gpupolicy/limits.go":
                dest = "internal/gpulimits/limits.go"
            if src == "render" and name in ("atmosphere.go", "atmosphere_test.go", "lens.go",
                                            "lens_test.go", "shaders/fog.wgsl", "shaders/lens.wgsl"):
                dest = str(Path(name).with_name("weather_" + Path(name).name))
            if src == "editor-src" and name == "studio/studio_test.go":
                dest = "studio/main_test.go"
            if src == "navigation" and name == "grid.go":
                dest = "search.go"
            current = modules.get(target, {}).get(dest)
            status, why = classify(src, name, f, target, current)
            records.append(dict(source=f"{src}/{name}", state=f["state"], input=f.get("sha256"),
                                destination=f"{target}/{dest}" if current else None,
                                output=current.get("sha256") if current else None, status=status, reason=why))
    return {"inventory": info["sha256"], "selection": selection, "platform_snapshot": platform_snapshot,
            "records": records, "unresolved": unresolved(info, records),
            "counts": dict(Counter(r["status"] for r in records))}


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--workspace", type=Path, default=ROOT / "integrated")
    p.add_argument("--manifest", type=Path, default=ROOT / "output/integration/E02/air.json")
    p.add_argument("--platform-repo", type=Path, help="offline Git history, defaults to the platform module cache")
    p.add_argument("--platform-snapshot", help="original Platform working-tree commit in --platform-repo")
    p.add_argument("--out", type=Path, default=OUTPUT / "changes.json")
    args = p.parse_args()
    result = trace(json.loads(args.manifest.read_text()), args.workspace.resolve(), args.platform_repo,
                   args.platform_snapshot)
    args.out.write_text(json.dumps(result, indent=2, sort_keys=True) + "\n")
    print(result["counts"])
    for name in result["unresolved"]:
        print(f"unresolved: {name}")
    raise SystemExit(1 if result["unresolved"] else 0)
