"""Verify a native Screen Play ZIP and optionally run its headless HUD check."""
import argparse
import json
from pathlib import Path
import platform
import re
import subprocess
import tempfile

import desktop

PACKAGE = "github.com/trogonengine/trogon/authoring/editor/examples/screen-play"
HUD = "Health 80% · Herbs left 1"


class SmokeError(Exception):
    """A fixed diagnostic safe to include in the report."""


def host_target():
    machine = platform.machine().lower()
    arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(machine, machine)
    target = f"{platform.system().lower()}-{arch}"
    if target not in desktop.TARGETS:
        raise SmokeError("unsupported host")
    return target


def check(archive, expected, *, execute=False):
    if not re.fullmatch(r"[0-9a-fA-F]{64}", expected):
        raise SmokeError("expected a trusted SHA-256 digest")
    target = host_target()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        stage = root / "game"
        # Verify the same bytes we hashed even if the original path changes.
        with tempfile.TemporaryFile(dir=root) as snapshot:
            with archive.open("rb") as source:
                digest = desktop.copy_digest(source, snapshot)
            if digest != expected.lower():
                raise SmokeError("archive digest mismatch")
            snapshot.seek(0)
            manifest = desktop.verify(snapshot, stage)
        if manifest["target"] != target:
            raise SmokeError("archive does not match host")
        if manifest["package"] != PACKAGE or manifest["name"] != "screen-play":
            raise SmokeError("expected a Screen Play build")
        if "assets/screens/hud.screen" not in manifest.get("assets", {}):
            raise SmokeError("missing packaged HUD")
        report = {"target": target, "sha256": digest, "status": "verified"}
        if execute:
            cwd = root / "empty"
            cwd.mkdir()
            exe = stage / desktop.executable("screen-play", target)
            try:
                game = subprocess.run([exe], cwd=cwd, stdin=subprocess.DEVNULL,
                                      capture_output=True, timeout=30)
            except subprocess.TimeoutExpired:
                raise SmokeError("game timed out") from None
            except OSError:
                raise SmokeError("game could not start") from None
            if game.returncode:
                raise SmokeError("game exited unsuccessfully")
            if game.stdout not in ((HUD + "\n").encode(), (HUD + "\r\n").encode()):
                raise SmokeError("unexpected HUD output")
            report.update(status="passed", hud=HUD)
        return report


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--sha256", required=True, help="ZIP digest from an independently trusted source")
    parser.add_argument("--execute", action="store_true", help="run the verified native game for up to 30 seconds")
    args = parser.parse_args(argv)
    try:
        report = check(args.archive, args.sha256, execute=args.execute)
    except SmokeError as exc:
        report = {"status": "failed", "error": str(exc)}
    except Exception:
        # Parser, filesystem and toolchain exceptions may contain private paths.
        report = {"status": "failed", "error": "archive verification failed"}
    print(json.dumps(report, sort_keys=True))
    return int(report["status"] == "failed")


if __name__ == "__main__":
    raise SystemExit(main())
