"""Wrap a verified Darwin arm64 game in a macOS app ZIP or a local signed PKG.

The default app ZIP is reproducible and needs no Apple tools. Read external
assets from Contents/Resources/assets relative to the bundle. source-build.json
describes the input files before any optional signing of the executable.
"""
import argparse
import os
from pathlib import Path
import plistlib
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import zipfile
import zlib

import desktop


def bundle_info(title, identifier, version, executable):
    if (not title.isprintable() or not title or title.startswith(".")
            or title != title.strip() or any(c in title for c in "/\\:")
            or len(title.encode("utf-8")) > 120):
        raise ValueError("invalid application name")
    label = r"[A-Za-z][A-Za-z0-9-]{0,62}"
    if (len(identifier) > 253 or "." not in identifier
            or any(not re.fullmatch(label, part) or part.endswith("-") for part in identifier.split("."))):
        raise ValueError("expected a reverse-DNS identifier")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("expected a numeric major.minor.patch version")
    return {
        "CFBundleDisplayName": title,
        "CFBundleName": title,
        "CFBundleIdentifier": identifier,
        "CFBundleExecutable": executable,
        "CFBundlePackageType": "APPL",
        "CFBundleInfoDictionaryVersion": "6.0",
        "CFBundleShortVersionString": version,
        "CFBundleVersion": version,
        "CFBundleIconFile": "AppIcon.icns",
        "LSApplicationCategoryType": "public.app-category.games",
        "NSHighResolutionCapable": True,
    }


def icns(path):
    """Wrap the supplied square PNG as one native ICNS image representation."""
    if path.stat().st_size > 16 << 20:
        raise ValueError("icon exceeds 16 MiB")
    png = path.read_bytes()
    if len(png) < 45 or not png.startswith(b"\x89PNG\r\n\x1a\n\0\0\0\rIHDR"):
        raise ValueError("expected a PNG icon")
    width, height = struct.unpack_from(">II", png, 16)
    kind = {128: b"ic07", 256: b"ic08", 512: b"ic09", 1024: b"ic10"}.get(width)
    if width != height or not kind:
        raise ValueError("use a square PNG of 128, 256, 512 or 1024 pixels")
    offset, has_data = 8, False
    while offset + 12 <= len(png):
        size, chunk = struct.unpack_from(">I4s", png, offset)
        end = offset + size + 12
        if end > len(png) or zlib.crc32(png[offset+4:end-4]) != struct.unpack_from(">I", png, end-4)[0]:
            raise ValueError("damaged PNG chunk")
        if chunk == b"IEND":
            if not has_data or size or end != len(png):
                break
            return struct.pack(">4sI4sI", b"icns", len(png)+16, kind, len(png)+8) + png
        has_data |= chunk == b"IDAT" and size > 0
        offset = end
    raise ValueError("incomplete PNG icon")


def check_signing(sign_identity, installer_identity):
    if installer_identity is not None and sign_identity is None:
        raise ValueError("installer requires a signed application")
    for identity in (sign_identity, installer_identity):
        if identity is not None and (not identity.strip() or not identity.isprintable()
                                     or identity.strip().startswith("-")):
            raise ValueError("an explicit signing identity is required")
    if sign_identity is not None and sys.platform != "darwin":
        raise ValueError("signing and PKG generation require macOS")


def archive_app(app, binary, candidate):
    with zipfile.ZipFile(candidate, "x") as z:
        for path in sorted(app.rglob("*")):
            if path.is_symlink():
                raise ValueError("unexpected symbolic link in application")
            if path.is_dir():
                continue
            info = desktop.entry(path.relative_to(app.parent).as_posix(),
                                 0o100755 if path == binary else 0o100644)
            info.file_size = path.stat().st_size
            with path.open("rb") as source, z.open(info, "w") as out:
                shutil.copyfileobj(source, out)
    with zipfile.ZipFile(candidate) as z:
        if z.testzip() is not None:
            raise ValueError("damaged application ZIP")


def build(archive, output, title, identifier, version, icon, sign_identity=None, installer_identity=None):
    check_signing(sign_identity, installer_identity)
    extension = ".pkg" if installer_identity else ".zip"
    if output.suffix.lower() != extension:
        raise ValueError(f"expected an output ending in {extension}")
    if os.path.lexists(output):
        raise FileExistsError(output)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        root = Path(tmp).resolve()
        source = root / "source"
        manifest = desktop.verify(archive, source)
        if manifest["target"] != "darwin-arm64":
            raise ValueError("expected a Darwin arm64 archive")
        info = bundle_info(title, identifier, version, manifest["name"])
        app = root / (title + ".app")
        contents = app / "Contents"
        resources = contents / "Resources"
        resources.mkdir(parents=True)
        binary = contents / "MacOS" / manifest["name"]
        binary.parent.mkdir()
        (source / manifest["name"]).rename(binary)
        (source / "build.json").rename(resources / "source-build.json")
        if manifest.get("assets"):
            (source / "assets").rename(resources / "assets")
        (contents / "Info.plist").write_bytes(plistlib.dumps(info))
        (resources / "AppIcon.icns").write_bytes(icns(icon))
        for path in [app, *app.rglob("*")]:
            path.chmod(0o755 if path.is_dir() or path == binary else 0o644)
        if sign_identity:
            subprocess.run(["/usr/bin/codesign", "--force", "--options", "runtime",
                            "--timestamp=none", "--sign", sign_identity, app], check=True)
            subprocess.run(["/usr/bin/codesign", "--verify", "--strict", app], check=True)
        candidate = root / ("installer" + extension)
        if installer_identity:
            subprocess.run(["/usr/bin/productbuild", "--component", app, "/Applications",
                            "--sign", installer_identity, "--timestamp=none", candidate], check=True)
            subprocess.run(["/usr/sbin/pkgutil", "--check-signature", candidate], check=True)
        else:
            archive_app(app, binary, candidate)
        os.link(candidate, output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--title", required=True)
    parser.add_argument("--identifier", required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--icon", required=True, type=Path)
    parser.add_argument("--sign-identity", help="macOS application signing identity for local testing")
    parser.add_argument("--installer-identity", help="macOS installer identity for a signed .pkg")
    args = parser.parse_args()
    build(**vars(args))
    with args.output.open("rb") as stream:
        print(desktop.copy_digest(stream), args.output)
