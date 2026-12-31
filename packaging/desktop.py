"""Build and verify a standalone Trogon game with optional external assets."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unicodedata
import zipfile

TARGETS = ("linux-amd64", "windows-amd64", "darwin-arm64")
PROFILES = ("debug", "release", "steam")
# Shared by staging, archive verification, repacking and offline patching.
# ZIP64 entry sizes are declared up front so large files stay streaming.
MAX_ASSETS = 200_000
MAX_ASSET_BYTES = 128 << 30
MAX_MANIFEST_BYTES = 64 << 20
MAX_EXE_BYTES = 512 << 20


def executable(name, target):
    if target not in TARGETS or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_-]{0,63}", name):
        raise ValueError("unsupported target or invalid executable name")
    if re.fullmatch(r"con|prn|aux|nul|com[1-9]|lpt[1-9]", name, re.I):
        raise ValueError("reserved device name")
    return name + (".exe" if target.startswith("windows") else "")


def asset_names(names):
    """Only portable, unambiguous regular file paths under assets/."""
    paths = {}
    for name in names:
        parts = name.split("/")
        if len(parts) < 2 or parts[0] != "assets" or len(name.encode()) > 1024:
            raise ValueError("invalid asset path")
        for index, part in enumerate(parts):
            if (not part or part.startswith(".") or part.endswith((" ", "."))
                    or len(part.encode()) > 255 or not part.isprintable()
                    or any(c in part for c in '<>:"\\|?*')
                    or re.fullmatch(r"con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³]", part.split(".")[0].rstrip(), re.I)):
                raise ValueError("invalid asset component " + repr(part))
            path = "/".join(parts[:index+1])
            key = unicodedata.normalize("NFC", path).casefold()
            record = (path, index == len(parts) - 1)
            if paths.setdefault(key, record) != record:
                raise ValueError("asset name collision " + path)


def collect_assets(root):
    if root is None:
        return {}
    if root.is_symlink() or not root.is_dir():
        raise ValueError("expected an asset directory")
    files = {}

    def fail(err):
        raise err

    for folder, dirs, names in os.walk(root, onerror=fail):
        for name in dirs + names:
            path = Path(folder) / name
            if path.is_symlink() or name.startswith("."):
                raise ValueError(f"refusing hidden file or symlink: {path}")
        for name in names:
            path = Path(folder) / name
            if not path.is_file():
                raise ValueError(f"expected a regular file: {path}")
            files["assets/" + path.relative_to(root).as_posix()] = path
    asset_names(files)
    check_file_limits(files)
    return files


def check_file_limits(files):
    if not files or len(files) > MAX_ASSETS or sum(p.stat().st_size for p in files.values()) > MAX_ASSET_BYTES:
        raise ValueError(f"expected 1 to {MAX_ASSETS} assets totaling at most {MAX_ASSET_BYTES >> 30} GiB")


def copy_digest(source, destination=None):
    h = hashlib.sha256()
    while chunk := source.read(1 << 20):
        h.update(chunk)
        if destination is not None:
            destination.write(chunk)
    return h.hexdigest()


def metadata(path, name, target, profile):
    # Inspect the binary with the installed Go tool. Do not let the working
    # directory select or download another toolchain during verification.
    env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOPROXY="off", GOFLAGS="")
    info = json.loads(subprocess.check_output(["go", "version", "-m", "-json", path],
                                              env=env, stderr=subprocess.PIPE))
    settings = {s["Key"]: s["Value"] for s in info["Settings"]}
    goos, arch = target.split("-")
    if (settings.get("GOOS"), settings.get("GOARCH"), settings.get("CGO_ENABLED"),
            settings.get("-trimpath")) != (goos, arch, "0", "true"):
        raise ValueError("unexpected platform, cgo or build flags")
    if profile not in PROFILES or settings.get("-tags") != "trogon_build_" + profile:
        raise ValueError("unknown build profile")
    # Local replacements can contain absolute checkout paths. Record their
    # logical dependency names and mark them as workspace builds instead.
    deps = {}
    for d in info.get("Deps", []):
        resolved = d.get("Replace", d)
        version = resolved.get("Version")
        deps[d["Path"]] = ({"module": resolved["Path"], "version": version}
                            if version and version != "(devel)" else {"local": True})
    with path.open("rb") as source:
        checksum = copy_digest(source)
    manifest = {"name": name, "target": target, "profile": profile, "go": info["GoVersion"],
                "package": info["Path"], "dependencies": deps, "sha256": checksum}
    if "vcs.revision" in settings:
        manifest["revision"] = settings["vcs.revision"]
        manifest["modified"] = settings.get("vcs.modified") == "true"
    return manifest


def verify(archive, destination=None):
    """Check all contents and optionally unpack into a fresh private stage."""
    with tempfile.TemporaryDirectory() as tmp, zipfile.ZipFile(archive) as z:
        names = z.namelist()
        if not 2 <= len(names) <= MAX_ASSETS + 2 or names[-1] != "build.json" or z.getinfo("build.json").file_size > MAX_MANIFEST_BYTES:
            raise ValueError("unexpected archive layout")
        manifest = json.loads(z.read("build.json"))
        exe = executable(manifest["name"], manifest["target"])
        files = manifest.get("assets", {})
        if not isinstance(files, dict) or names != [exe, *sorted(files), "build.json"]:
            raise ValueError("unexpected archive entries")
        asset_names(files)
        if z.getinfo(exe).file_size > MAX_EXE_BYTES or sum(z.getinfo(n).file_size for n in files) > MAX_ASSET_BYTES:
            raise ValueError("oversized archive")
        if any(i.orig_filename != i.filename or i.external_attr >> 16 !=
               (0o100755 if i.filename == exe else 0o100644) for i in z.infolist()):
            raise ValueError("unexpected ZIP name or permissions")
        root = Path(tmp)
        if destination is not None:
            root = Path(destination)
            root.mkdir(mode=0o700)
        binary = root / exe
        with z.open(exe) as source, binary.open("xb") as out:
            if copy_digest(source, out) != manifest["sha256"]:
                raise ValueError("binary checksum mismatch")
        binary.chmod(0o755)
        actual = metadata(binary, manifest["name"], manifest["target"], manifest["profile"])
        if files:
            actual["assets"] = files
        if actual != manifest:
            raise ValueError("build metadata mismatch")
        for name, expected in files.items():
            with z.open(name) as source:
                if destination is None:
                    checksum = copy_digest(source)
                else:
                    path = root / name
                    path.parent.mkdir(parents=True, exist_ok=True)
                    with path.open("xb") as out:
                        checksum = copy_digest(source, out)
            if checksum != expected:
                raise ValueError(f"asset checksum mismatch: {name}")
        if destination is not None:
            (root / "build.json").write_bytes(z.read("build.json"))
    return manifest


def entry(filename, mode=0o100644):
    info = zipfile.ZipInfo(filename)
    info.create_system = 3
    info.external_attr = mode << 16
    info.compress_type = zipfile.ZIP_DEFLATED
    return info


def select_files(output, assets, content):
    if content is not None and assets is not None:
        raise ValueError("choose either assets or a content spec")
    if assets is not None and output.resolve().is_relative_to(assets.resolve()):
        raise ValueError("keep build output outside the asset directory")
    if content is not None:
        from content import collect
        return collect(content, output)
    return collect_assets(assets)


def publish(output, binary, manifest, files):
    exe = executable(manifest["name"], manifest["target"])
    manifest = dict(manifest)
    manifest.pop("assets", None)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        candidate = Path(tmp) / "candidate.zip"
        with zipfile.ZipFile(candidate, "x") as z:
            with z.open(entry(exe, 0o100755), "w") as out:
                if copy_digest(binary, out) != manifest["sha256"]:
                    raise ValueError("binary checksum mismatch")
            for filename, path in sorted(files.items()):
                info = entry(filename)
                info.file_size = path.stat().st_size
                with path.open("rb") as source, z.open(info, "w") as out:
                    manifest.setdefault("assets", {})[filename] = copy_digest(source, out)
            z.writestr(entry("build.json"), json.dumps(manifest, sort_keys=True).encode())
        verify(candidate)
        # Publish only a complete, verified build. Never replace an existing archive.
        os.link(candidate, output)


def repack(base, output, *, assets=None, content=None):
    """Use the exact base executable with a complete replacement asset selection."""
    if assets is None and content is None:
        raise ValueError("expected assets or a content spec")
    files = select_files(output, assets, content)
    manifest = verify(base)
    exe = executable(manifest["name"], manifest["target"])
    with zipfile.ZipFile(base) as src, src.open(exe) as binary:
        publish(output, binary, manifest, files)


def build(project, output, name, target, profile, assets=None, windowed=False, *, content=None,
          standalone=False):
    """Compile project. A standalone build ignores any workspace and records the Git revision."""
    if profile not in PROFILES:
        raise ValueError("unknown build profile")
    files = select_files(output, assets, content)
    exe = executable(name, target)
    goos, arch = target.split("-")
    env = dict(os.environ, CGO_ENABLED="0", GOOS=goos, GOARCH=arch, GOAMD64="v1", GOFLAGS="")
    if standalone:
        env["GOWORK"] = "off"
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        binary = Path(tmp) / exe
        flags = ["-gcflags=all=-N -l"] if profile == "debug" else []
        linker = [] if profile == "debug" else ["-s", "-w"]
        if windowed and goos == "windows":
            linker.append("-H=windowsgui")
        if linker:
            flags.append("-ldflags=" + " ".join(linker))
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath",
                        "-buildvcs=" + ("true" if standalone else "false"),
                        "-tags=trogon_build_" + profile, *flags, "-o", binary.resolve(), "."],
                       cwd=project, env=env, check=True)
        manifest = metadata(binary, name, target, profile)
        with binary.open("rb") as source:
            publish(output, source, manifest, files)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    pack = commands.add_parser("build")
    pack.add_argument("project", type=Path)
    pack.add_argument("output", type=Path)
    pack.add_argument("--name", default="game")
    pack.add_argument("--target", choices=TARGETS, required=True)
    pack.add_argument("--profile", choices=PROFILES, default="release")
    refresh = commands.add_parser("repack", help="replace assets without recompiling the game")
    refresh.add_argument("base", type=Path)
    refresh.add_argument("output", type=Path)
    for command in (pack, refresh):
        inputs = command.add_mutually_exclusive_group(required=command is refresh)
        inputs.add_argument("--assets", type=Path, help="package this directory under assets/")
        inputs.add_argument("--content", type=Path, help="select staged assets using a JSON content spec")
    pack.add_argument("--windowed", action="store_true", help="suppress the Windows console")
    check = commands.add_parser("verify")
    check.add_argument("output", type=Path)
    args = parser.parse_args()
    if args.command == "build":
        build(args.project, args.output, args.name, args.target, args.profile,
              args.assets, args.windowed, content=args.content)
    elif args.command == "repack":
        repack(args.base, args.output, assets=args.assets, content=args.content)
    else:
        verify(args.output)
    with args.output.open("rb") as f:
        print(copy_digest(f), args.output)
