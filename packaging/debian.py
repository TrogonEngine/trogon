"""Build an unprivileged Debian installer from a verified desktop archive."""
import argparse
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import tempfile

import desktop


def put(root, filename, text, mode=0o644):
    path = root / filename
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")
    path.chmod(mode)
    return path


def build(archive, output, version, title, maintainer, icon=None):
    if not re.fullmatch(r"[0-9][A-Za-z0-9.+~]*", version):
        raise ValueError("invalid Debian version")
    if not title.strip() or not title.isprintable() or "\\" in title:
        raise ValueError("invalid application title")
    if not maintainer.isprintable() or not re.fullmatch(r"[^<>]+ <[^<> ]+@[^<> ]+>", maintainer):
        raise ValueError("expected Name <email> for the maintainer")
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        stage = Path(tmp)
        root = stage / "package"
        payload = stage / "game"
        manifest = desktop.verify(archive, payload)
        if manifest["target"] != "linux-amd64":
            raise ValueError("expected a Linux x86-64 archive")
        exe = manifest["name"]
        package = exe.lower().replace("_", "-")
        if len(package) < 2:
            raise ValueError("Debian package names need at least two characters")
        assets = (payload / "assets").exists()
        (root / "usr/lib").mkdir(parents=True)
        payload.rename(root / "usr/lib" / package)
        put(root, "DEBIAN/control", f"""Package: {package}
Version: {version}
Architecture: amd64
Section: games
Priority: optional
Maintainer: {maintainer}
Recommends: libvulkan1, libx11-6, libwayland-client0
Description: {title}
""")
        # Assets are relative to the program directory, even from a shell.
        # Without them, file arguments stay relative to the player's folder.
        start = f"cd /usr/lib/{package} || exit 1\nexec ./{exe}" if assets else f"exec /usr/lib/{package}/{exe}"
        put(root, "usr/bin/" + package, f"""#!/bin/sh
{start} "$@"
""", 0o755)
        icon_line = ""
        if icon is not None:
            with icon.open("rb") as source:
                header = source.read(24)
            if len(header) != 24 or not header.startswith(b"\x89PNG\r\n\x1a\n\0\0\0\rIHDR"):
                raise ValueError("expected a PNG icon")
            w, h = struct.unpack(">II", header[16:])
            if w != h or w not in (16, 24, 32, 48, 64, 128, 256, 512, 1024):
                raise ValueError("unsupported icon dimensions")
            path = root / f"usr/share/icons/hicolor/{w}x{h}/apps/{package}.png"
            path.parent.mkdir(parents=True)
            shutil.copyfile(icon, path)
            icon_line = f"Icon={package}\n"
        launcher = put(root, f"usr/share/applications/{package}.desktop", f"""[Desktop Entry]
Type=Application
Name={title}
Exec=/usr/bin/{package}
{icon_line}Terminal=false
Categories=Game;
""")
        if shutil.which("desktop-file-validate"):
            subprocess.run(["desktop-file-validate", launcher], check=True)
        for path in [root, *root.rglob("*")]:
            if path.is_dir():
                path.chmod(0o755)
            elif not os.access(path, os.X_OK):
                path.chmod(0o644)
        candidate = stage / "installer.deb"
        env = dict(os.environ, SOURCE_DATE_EPOCH="946684800")
        subprocess.run(["dpkg-deb", "--root-owner-group", "-Zxz", "-z3", "--build", root, candidate],
                       env=env, check=True)
        subprocess.run(["dpkg-deb", "--info", candidate], check=True, stdout=subprocess.DEVNULL)
        os.link(candidate, output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--version", required=True)
    parser.add_argument("--title", required=True)
    parser.add_argument("--maintainer", required=True)
    parser.add_argument("--icon", type=Path)
    args = parser.parse_args()
    build(args.archive, args.output, args.version, args.title, args.maintainer, args.icon)
    with args.output.open("rb") as f:
        print(desktop.copy_digest(f), args.output)
