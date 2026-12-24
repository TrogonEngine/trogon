"""Build a Windows amd64 per-user installer. Run the same EXE again to remove."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import zipfile

import desktop

ROOT = Path(__file__).resolve().parent


def sign(path, certificate):
    """Use an explicitly selected certificate in the current user's store."""
    if not re.fullmatch(r"[A-Fa-f0-9]{40}", certificate):
        raise ValueError("expected a certificate thumbprint")
    if os.name != "nt":
        raise ValueError("Authenticode signing requires Windows")
    tool = shutil.which("signtool.exe")
    if not tool:
        raise ValueError("add the Windows SDK SignTool directory to PATH")
    subprocess.run([tool, "sign", "/sha1", certificate, "/fd", "SHA256", path], check=True)
    subprocess.run([tool, "verify", "/pa", path], check=True)


def check_title(title):
    """The title names the Start menu shortcut, so it follows the rules for Windows file names."""
    if len(title) > 76 or "/" in title or title != title.strip() or title.endswith("."):
        raise ValueError(f"invalid display title {title!r}")
    try:
        desktop.asset_names(["assets/" + title + ".lnk"])
    except ValueError as err:
        raise ValueError(f"invalid display title {title!r}") from err


def prepare(archive, stage, title, icon, certificate=None):
    check_title(title)
    files = stage / "files"
    manifest = desktop.verify(archive, files)
    if manifest["target"] != "windows-amd64":
        raise ValueError("expected a Windows x86-64 package")
    exe = desktop.executable(manifest["name"], manifest["target"])
    names = [exe, "build.json", *sorted(manifest.get("assets", {}))]
    if certificate is not None:
        sign(files / exe, certificate)
        # Keep the original provenance distinct from the signed file hashes.
        (files / "build.json").rename(files / "source-build.json")
        names[1] = "source-build.json"
    if icon:
        shutil.copyfile(icon, files / "game.ico")
        names.append("game.ico")
    hashes = {}
    with zipfile.ZipFile(stage / "payload.zip", "x") as z:
        for name in names:
            with (files / name).open("rb") as source, z.open(desktop.entry(name), "w") as dest:
                hashes[name] = desktop.copy_digest(source, dest)
    if (stage / "payload.zip").stat().st_size > 1 << 30:
        raise ValueError("embedded installer payload exceeds 1 GiB")
    info = {"title": title, "name": manifest["name"], "files": hashes}
    (stage / "info.json").write_text(json.dumps(info, sort_keys=True), encoding="utf-8")
    for src in (ROOT / "windows").glob("*.go.in"):
        shutil.copyfile(src, stage / src.stem)
    (stage / "go.mod").write_text("module trogon.local/installer\n\ngo 1.27.0\n")
    return info


def build(archive, output, title, icon=None, certificate=None):
    if os.path.lexists(output):
        raise FileExistsError(output)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        stage = Path(tmp).resolve()
        info = prepare(archive, stage, title, icon, certificate)
        env = dict(os.environ, GOWORK="off", CGO_ENABLED="0", GOFLAGS="", GOPROXY="off")
        env.pop("GOOS", None)
        env.pop("GOARCH", None)
        tool = ["go", "run", "-trimpath", "./tools/winmanifest"]
        resources = ["-name", "Trogon." + info["name"] + ".Setup", "-arch", "amd64", "-o", stage]
        if icon:
            resources.extend(["-icon", stage / "files/game.ico"])
        subprocess.run(tool + resources, cwd=ROOT.parent, env=env, check=True)
        exe = stage / "Setup.exe"
        subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -H=windowsgui",
                        "-o", exe, "."], cwd=stage, env=dict(env, GOOS="windows", GOARCH="amd64"), check=True)
        subprocess.run(tool + ["-check", exe], cwd=ROOT.parent, env=env, check=True)
        if certificate is not None:
            sign(exe, certificate)
        os.link(exe, output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--title", required=True)
    parser.add_argument("--icon", type=Path)
    parser.add_argument("--certificate", help="Windows signing certificate thumbprint")
    args = parser.parse_args()
    build(args.archive, args.output, args.title, args.icon, args.certificate)
    with args.output.open("rb") as f:
        print(desktop.copy_digest(f), args.output)
