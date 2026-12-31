"""Prepare desktop archives of a game for upload to Steam. Nothing is uploaded."""
import argparse
import os
from pathlib import Path
import re
import shutil
import struct
import tempfile

import desktop

# Where the library is in the developer's Steamworks SDK. It belongs to Valve
# and is only copied from there into the game that the developer uploads.
LIBRARIES = {
    "linux-amd64": "redistributable_bin/linux64/libsteam_api.so",
    "windows-amd64": "redistributable_bin/win64/steam_api64.dll",
}


def check_library(path, target):
    """The right file is easily mixed up with the one for 32 bits."""
    with path.open("rb") as f:
        head = f.read(4096)
    if target == "linux-amd64":
        good = head[:5] == b"\x7fELF\x02" and head[18:20] == b"\x3e\x00"
    else:
        at = struct.unpack_from("<I", head, 60)[0] if len(head) >= 64 else 0
        good = head[:2] == b"MZ" and head[at:at+6] == b"PE\0\0\x64\x86"
    if not good:
        raise ValueError(f"{path} is not the 64-bit library for {target}")


def build_script(app, depots, description):
    """The app build script for steamcmd, with paths relative to itself."""
    if not description.isprintable() or '"' in description or "\\" in description:
        raise ValueError("the description cannot contain quotes, backslashes or line breaks")
    lines = ['"AppBuild"', "{", f'\t"AppID" "{app}"', f'\t"Desc" "{description}"',
             '\t"ContentRoot" "content"', '\t"BuildOutput" "output"', '\t"Depots"', "\t{"]
    for target, depot in sorted(depots.items()):
        lines += [f'\t\t"{depot}"', "\t\t{", '\t\t\t"FileMapping"', "\t\t\t{",
                  f'\t\t\t\t"LocalPath" "{target}/*"', '\t\t\t\t"DepotPath" "."',
                  '\t\t\t\t"Recursive" "1"', "\t\t\t}", "\t\t}"]
    return "\n".join(lines + ["\t}", "}", ""])


def stage(archives, output, sdk, app, depots, description=""):
    """Write the content of each depot and the build script into a new folder."""
    ids = [app, *depots.values()]
    if any(not 0 < i < 1 << 32 for i in ids) or len(set(depots.values())) != len(depots):
        raise ValueError("expected an app ID and a depot ID of its own for each system")
    script = build_script(app, depots, description)
    if output.exists():
        raise ValueError(f"{output} is already there")
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        root = Path(tmp) / "steam"
        (root / "content").mkdir(parents=True)
        (root / "output").mkdir()
        names = {}
        for archive in archives:
            unpacked = Path(tmp) / "unpacked"
            manifest = desktop.verify(archive, unpacked)
            target = manifest["target"]
            if target not in LIBRARIES or target not in depots or target in names:
                raise ValueError(f"expected one archive for each depot, not {archive} for {target}")
            names[target] = manifest["name"]
            # With this file the game would not start through Steam.
            if any(p.name.casefold() == "steam_appid.txt" for p in unpacked.rglob("*")):
                raise ValueError(f"{archive} has a steam_appid.txt, which is for development only")
            if sdk is not None:
                library = sdk / LIBRARIES[target]
                check_library(library, target)
                shutil.copyfile(library, unpacked / library.name)
            os.chmod(unpacked, 0o755)
            unpacked.rename(root / "content" / target)
        if names.keys() != depots.keys() or len(set(names.values())) != 1:
            raise ValueError("expected an archive of the same game for each depot")
        (root / "app_build.vdf").write_text(script, encoding="utf-8")
        root.rename(output)


def depot(text):
    match = re.fullmatch(r"([a-z0-9-]+)=(\d+)", text)
    if not match or match[1] not in LIBRARIES:
        raise argparse.ArgumentTypeError("expected linux-amd64=ID or windows-amd64=ID")
    return match[1], int(match[2])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archives", type=Path, nargs="+", help="ZIP files from desktop.py or game.py")
    parser.add_argument("output", type=Path, help="new directory")
    api = parser.add_mutually_exclusive_group(required=True)
    api.add_argument("--sdk", type=Path, help="the sdk directory of your Steamworks SDK")
    api.add_argument("--no-steam-api", action="store_true", help="stage a game that does not use the Steam API")
    parser.add_argument("--app", type=int, required=True)
    parser.add_argument("--depot", type=depot, action="append", required=True, metavar="SYSTEM=ID")
    parser.add_argument("--description", default="", help="shown to you in the list of builds")
    args = parser.parse_args()
    if len({d[0] for d in args.depot}) != len(args.depot):
        parser.error("a system has two depots")
    stage(args.archives, args.output, args.sdk, args.app, dict(args.depot), args.description)
    print(f"Upload it with: steamcmd +login YOUR_ACCOUNT +run_app_build {args.output.resolve() / 'app_build.vdf'} +quit")
