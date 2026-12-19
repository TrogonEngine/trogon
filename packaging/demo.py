"""Build the SDK window demo and unsigned desktop packages in a new directory."""
import argparse
from pathlib import Path
import tempfile

import debian
import desktop
import macos
import release
import windows

SDK = Path(__file__).resolve().parents[1]
BRAND = SDK / "docs/brand"
NAME = "trogon-demo"
TITLE = "Trogon Demo"


def build(output):
    if output.exists() or output.is_symlink():
        raise FileExistsError(output)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        stage = Path(tmp).resolve() / "packages"
        stage.mkdir()
        archives = {}
        for target in desktop.TARGETS:
            archive = stage / f"trogon-{target}.zip"
            desktop.build(SDK / "cmd/window", archive, NAME, target, "release", windowed=True)
            archives[target] = archive
        debian.build(archives["linux-amd64"], stage / "trogon-demo-amd64.deb", "0.1.0~local",
                     TITLE, "Local Build <build@example.invalid>", BRAND / "trogon-icon.png")
        macos.build(archives["darwin-arm64"], stage / "trogon-macos-app.zip",
                    TITLE, "org.trogonengine.demo", "0.1.0", BRAND / "trogon-icon.png")
        windows.build(archives["windows-amd64"], stage / "trogon-setup.exe",
                      TITLE, BRAND / "trogon.ico")
        names = [p.name for p in stage.iterdir()]
        release.publish(stage / release.LIST, release.checksums(stage, names))
        release.validate(stage)
        stage.rename(output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    build(args.output)
    print((args.output / release.LIST).read_text(), end="")
