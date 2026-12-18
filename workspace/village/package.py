"""Build a reproducible, standalone Linux tarball with a player and a smaller MCP executable."""
from pathlib import Path
import argparse
import gzip
import hashlib
import io
import os
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent


def build(output):
    env = dict(os.environ, GOWORK="off", GOENV="off", CGO_ENABLED="0", GOFLAGS="",
               GOOS="linux", GOARCH="amd64", GOAMD64="v1")

    def go(*args):
        return subprocess.check_output(["go", *args], cwd=ROOT, env=env)

    deps = go("list", "-buildvcs=false", "-mod=readonly", "-tags=nullbackend", "-deps", ".").decode().splitlines()
    forbidden = ("github.com/trogonengine/gpu", "github.com/trogonengine/render",
                 "github.com/trogonengine/platform", "github.com/trogonengine/goffi",
                 "github.com/trogonengine/editor/studio", "runtime/cgo")
    for dep in deps:
        if any(dep == name or dep.startswith(name + "/") for name in forbidden):
            raise ValueError(f"agent unexpectedly links {dep}")

    with tempfile.TemporaryDirectory() as folder:
        files = {"README.md": (ROOT / "README.md").read_bytes(),
                 "schedule.json": (ROOT / "scenes/schedule.json").read_bytes()}
        for name, tags in [("pineford-agent", ["-tags=nullbackend"]), ("pineford", [])]:
            path = Path(folder) / name
            go("build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w",
               *tags, "-o", str(path), ".")
            files[name] = path.read_bytes()
        files["SHA256SUMS"] = "".join(
            f"{hashlib.sha256(data).hexdigest()}  {name}\n" for name, data in files.items()
        ).encode()
        with output.open("xb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as gz:
            with tarfile.open(fileobj=gz, mode="w|", format=tarfile.USTAR_FORMAT) as archive:
                for name, data in files.items():
                    info = tarfile.TarInfo("pineford/" + name)
                    info.mode = 0o755 if name.startswith("pineford") else 0o644
                    info.size = len(data)
                    archive.addfile(info, io.BytesIO(data))
    print(hashlib.sha256(output.read_bytes()).hexdigest(), output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    build(parser.parse_args().archive)
