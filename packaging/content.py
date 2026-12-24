"""Select files from explicitly staged content roots for a desktop build."""
from fnmatch import fnmatchcase
import json
from pathlib import Path

import desktop


def _unique_fields(pairs):
    fields = {}
    for key, value in pairs:
        if key in fields:
            raise ValueError(f"duplicate content field: {key}")
        fields[key] = value
    return fields


def _path(value):
    if not isinstance(value, str):
        raise ValueError("expected a relative content path")
    desktop.asset_names(["assets/" + value])
    return value


def _patterns(values):
    if not isinstance(values, list):
        raise ValueError("expected a list of content patterns")
    patterns = []
    for value in values:
        if not isinstance(value, str):
            raise ValueError("expected a content pattern")
        _path(value.replace("*", "x").replace("?", "x"))
        parts = value.split("/")
        if any("**" in part and part != "**" for part in parts):
            raise ValueError("** must be a whole path component")
        patterns.append(parts)
    return patterns


def _matches(parts, pattern):
    # Only * and ? are special. fnmatch would also read [1] as a character set.
    pattern = [component.replace("[", "[[]") for component in pattern]
    # Track reachable offsets so repeated ** never require backtracking.
    offsets = {0}
    for component in pattern:
        if component == "**":
            offsets = range(min(offsets), len(parts) + 1)
        else:
            offsets = {i + 1 for i in offsets
                       if i < len(parts) and fnmatchcase(parts[i], component)}
        if not offsets:
            return False
    return len(parts) in offsets


def collect(spec: Path, output: Path | None = None) -> dict[str, Path]:
    """Map archive names to staged files. Required names are relative to assets/."""
    if spec.is_symlink() or not spec.is_file():
        raise ValueError("expected a regular content spec file")
    plan = json.loads(spec.read_text(encoding="utf-8"), object_pairs_hook=_unique_fields)
    if not isinstance(plan, dict) or plan.keys() - {"roots", "required"}:
        raise ValueError("invalid content spec")
    roots = plan.get("roots")
    if not isinstance(roots, list) or not roots:
        raise ValueError("expected one or more staged content roots")
    required = plan.get("required", [])
    if not isinstance(required, list):
        raise ValueError("expected a list of required assets")

    files = {}
    for entry in roots:
        if not isinstance(entry, dict) or entry.keys() - {"path", "prefix", "include", "exclude"}:
            raise ValueError("invalid staged content root")
        root = spec.parent
        for part in _path(entry.get("path")).split("/"):
            root /= part
            if root.is_symlink():
                raise ValueError(f"refusing symlink in content root: {root}")
        if output is not None and output.resolve().is_relative_to(root.resolve()):
            raise ValueError("keep build output outside staged content roots")
        prefix = entry.get("prefix", "")
        if prefix != "":
            prefix = _path(prefix) + "/"
        include = _patterns(entry.get("include", ["**"]))
        exclude = _patterns(entry.get("exclude", []))
        if not include:
            raise ValueError("expected one or more include patterns")
        for name, path in desktop.collect_assets(root).items():
            relative = name.removeprefix("assets/")
            parts = relative.split("/")
            if not any(_matches(parts, p) for p in include) or any(_matches(parts, p) for p in exclude):
                continue
            target = "assets/" + prefix + relative
            if target in files:
                raise ValueError(f"asset name collision {target}")
            files[target] = path

    desktop.asset_names(files)
    for name in required:
        if "assets/" + _path(name) not in files:
            raise ValueError(f"missing required asset: {name}")
    desktop.check_file_limits(files)
    return dict(sorted(files.items()))
