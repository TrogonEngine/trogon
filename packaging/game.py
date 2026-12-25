"""Build a game's Linux and Windows release files from its release.json."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import tempfile

import debian
import desktop
import release
import smoke
import windows

SDK = Path(__file__).resolve().parents[1]
TARGETS = ("linux-amd64", "windows-amd64")
CONFIG = "release.json"
REQUIRED = {"name", "title", "maintainer"}
OPTIONAL = {"icon", "package", "assets", "content", "check"}
LFS_POINTER = b"version https://git-lfs.github.com/spec/"
VERSION = re.compile(r"v(\d+\.\d+\.\d+)(?:-((?:alpha|beta|rc)\.\d+))?(?:-(\d+)-g([0-9a-f]+))?", re.ASCII)


def load(game, generated=None):
    config = json.loads((game / CONFIG).read_text(encoding="utf-8"))
    if not isinstance(config, dict) or not REQUIRED <= set(config) <= REQUIRED | OPTIONAL:
        raise ValueError(f"{CONFIG} needs {sorted(REQUIRED)} and allows {sorted(OPTIONAL)}")
    check = config.setdefault("check", [])
    if not isinstance(check, list) or not all(isinstance(v, str) for v in [*check, *(
            config[k] for k in config if k != "check")]):
        raise ValueError(f"unexpected value type in {CONFIG}")
    config.setdefault("package", ".")
    for key in ("package", "icon", "assets", "content"):
        if key in config:
            base = generated if generated and key in ("assets", "content") else game
            path = (base / config[key]).resolve()
            if not path.is_relative_to(base.resolve()) or not path.exists():
                raise ValueError(f"{key} must name an existing path inside the game")
            config[key] = path
    config.setdefault("icon", SDK / "packaging/icon.png")
    desktop.executable(config["name"], "windows-amd64")
    windows.check_title(config["title"])
    return config


def describe(game):
    """The tag at HEAD, or the last one with the number of commits since."""
    run = subprocess.run(["git", "describe", "--tags", "--match", "v[0-9]*", "HEAD"],
                         cwd=game, capture_output=True, text=True)
    if run.returncode == 0:
        return run.stdout.strip()
    count, head = (subprocess.check_output(["git", *args], cwd=game, text=True).strip() for args in (
        ["rev-list", "--count", "HEAD"], ["rev-parse", "--short", "HEAD"]))
    return f"v0.0.0-{count}-g{head}"


def debian_version(version):
    """Order pre-releases before their release and later commits after it."""
    match = VERSION.fullmatch(version)
    if not match:
        raise ValueError(f"unsupported version {version!r}, expected v1.2.3 or v1.2.3-beta.1")
    base, pre, commits, head = match.groups()
    return base + ("~" + pre if pre else "") + (f"+{commits}.g{head}" if commits else "")


def check_lfs(repo):
    """Refuse Git LFS pointers, the short texts Git leaves in place of files it did not download."""
    names = subprocess.check_output(["git", "ls-files", "-z", ":(attr:filter=lfs)"], cwd=repo, text=True)
    missing = []
    for name in filter(None, names.split("\0")):
        path = repo / name
        if path.is_file():
            with path.open("rb") as source:
                if source.read(len(LFS_POINTER)) == LFS_POINTER:
                    missing.append(name)
    if missing:
        raise ValueError("these files are Git LFS pointers. Run git lfs install, then git lfs pull in the game:\n"
                         + "\n".join(missing))


def snapshot(game, destination, allow_modified):
    """Clone HEAD, so a release holds committed files only and the checkout stays untouched."""
    def git(*args, cwd=game):
        return subprocess.check_output(["git", *args], cwd=cwd, text=True)

    if Path(git("rev-parse", "--show-toplevel").strip()).resolve() != game:
        raise ValueError(f"{CONFIG} belongs at the root of the game's Git repository")
    dirty = git("status", "--porcelain")
    if dirty and not allow_modified:
        raise ValueError("commit the game's changes before a release build:\n" + dirty)
    check_lfs(game)
    git("clone", "-q", "--shared", *(["--no-checkout"] if dirty else []), game, destination)
    if dirty:
        # Start without files, so those the game removed or renamed stay out.
        git("reset", "-q", cwd=destination)
        for name in filter(None, git("ls-files", "-z", "--cached", "--others", "--exclude-standard").split("\0")):
            if (game / name).is_file():
                (destination / name).parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(game / name, destination / name)
    check_lfs(destination)
    with (destination / ".git/info/exclude").open("a") as out:
        out.write("rsrc_windows_*.syso\n")


def ico(png):
    """Wrap a 256 pixel PNG in the container Windows expects."""
    if png[:16] != b"\x89PNG\r\n\x1a\n\0\0\0\rIHDR" or struct.unpack(">II", png[16:24]) != (256, 256):
        raise ValueError("expected a 256x256 PNG icon")
    return struct.pack("<3H4B2H2I", 0, 1, 1, 0, 0, 0, 0, 1, 32, len(png), 22) + png


def resources(stage, name, icon):
    """Give the game its icon and per-monitor DPI manifest. Only Windows builds link these."""
    env = dict(os.environ, GOWORK="off", CGO_ENABLED="0", GOFLAGS="")
    env.pop("GOOS", None)
    env.pop("GOARCH", None)
    subprocess.run(["go", "run", "-trimpath", "./tools/winmanifest", "-name", "Trogon." + name,
                    "-arch", "amd64", "-icon", icon, "-o", stage], cwd=SDK, env=env, check=True)


def build(game, output, version=None, allow_modified=False):
    game = game.resolve()
    if os.path.lexists(output):
        raise FileExistsError(output)
    generated = load(game)
    version = version or describe(game)
    deb = debian_version(version)
    name = generated["name"]
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        root = Path(tmp).resolve()
        snapshot(game, root / "source", allow_modified)
        # Code and icon come from the snapshot. Assets may be generated and ignored by Git.
        config = load(root / "source", game)
        stage = root / "release"
        stage.mkdir()
        icon = root / "game.ico"
        icon.write_bytes(ico(config["icon"].read_bytes()))
        if not list(config["package"].glob("rsrc_windows_amd64.syso")):
            resources(config["package"], name, icon)
        archives = {}
        for target in TARGETS:
            archive = archives[target] = stage / f"{name}-{version}-{target}.zip"
            desktop.build(config["package"], archive, name, target, "release", config.get("assets"),
                          windowed=True, content=config.get("content"), standalone=True)
            manifest = desktop.verify(archive)
            local = [d for d, v in manifest["dependencies"].items() if "local" in v]
            if local:
                raise ValueError("release builds need published modules, found local " + ", ".join(local))
            if manifest["modified"] and not allow_modified:
                raise ValueError("the snapshot changed during the build")
        debian.build(archives["linux-amd64"], stage / f"{name}-{version}-linux-amd64.deb", deb,
                     config["title"], config["maintainer"], config["icon"])
        windows.build(archives["windows-amd64"], stage / f"{name}-{version}-windows-amd64-setup.exe",
                      config["title"], icon)
        names = [p.name for p in stage.iterdir()]
        release.publish(stage / release.LIST, release.checksums(stage, names))
        release.validate(stage)
        stage.rename(output)


def check(game, output):
    """Start this host's archive with the game's own check arguments."""
    config = load(game)
    release.validate(output)
    target = smoke.host_target()
    archives = list(output.glob(f"{config['name']}-*-{target}.zip"))
    if len(archives) != 1:
        raise ValueError(f"expected one {target} archive in {output}")
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        desktop.verify(archives[0], root / "game")
        (root / "empty").mkdir()
        if config["check"]:
            exe = root / "game" / desktop.executable(config["name"], target)
            subprocess.run([exe, *config["check"]], cwd=root / "empty", stdin=subprocess.DEVNULL,
                           timeout=120, check=True)
    return archives[0].name


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    make = commands.add_parser("build", help="write the archives, installers and SHA256SUMS to a new directory")
    make.add_argument("game", type=Path)
    make.add_argument("output", type=Path)
    make.add_argument("--version", help="release tag, such as v0.1.0. Default: git describe")
    make.add_argument("--allow-modified", action="store_true", help="accept uncommitted changes, for a trial")
    test = commands.add_parser("check", help="verify the files and start this host's build")
    test.add_argument("game", type=Path)
    test.add_argument("output", type=Path)
    args = parser.parse_args()
    if args.command == "build":
        build(args.game, args.output, args.version, args.allow_modified)
        print((args.output / release.LIST).read_text(), end="")
    else:
        print("passed", check(args.game, args.output))
