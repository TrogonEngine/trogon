"""Interrupt the actual Studio material command in a disposable project."""
import argparse
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile

import integrate


def run(out):
    root = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(root, info)
    out.mkdir(parents=True, exist_ok=False)
    env = dict(os.environ, GOWORK=str(root / "go.work"), CGO_ENABLED="0", GOFLAGS="-buildvcs=false",
               GOPROXY="off", GONOPROXY="none", GOENV="off")
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "editor"
        subprocess.run(["go", "build", "-o", binary, "./editor-src/cmd/editor"], cwd=root, env=env, check=True)
        env.update(HOME=tmp, XDG_CONFIG_HOME=tmp, XDG_CACHE_HOME=tmp)
        assets = Path(tmp) / "assets"
        assets.mkdir()
        material = assets / "wall.material"
        sidecar = assets / "wall.material.meta"
        guid = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"
        meta = json.dumps(dict(schema_version=1, guid=guid, importer="material"))
        sidecar.write_text(meta)
        original = '{"schema_version":1,"roughness":0.1}'
        material.write_text(original)
        source = Path(tmp) / "proposed.material"
        # Padding provides a window for process-level SIGINT during real I/O.
        source.write_bytes(b" " * (16 << 20) + b'{"schema_version":1,"roughness":0.8}')
        args = [binary, "-project", tmp, "-reimport-material", material.name, source]
        with subprocess.Popen(args, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True) as process:
            first = process.stdout.readline()
            if first != "reading wall.material\n":
                raise RuntimeError(first)
            process.send_signal(signal.SIGINT)
            log = first + process.communicate(timeout=30)[0]
            (out / "interrupt.log").write_text(log)
            if process.returncode != 1 or "context canceled" not in log or material.read_text() != original:
                raise RuntimeError("interruption failed to preserve the material")
        if sidecar.read_text() != meta or set(assets.iterdir()) != {material, sidecar}:
            raise RuntimeError("interruption left residue or changed the sidecar")
        result = subprocess.run(args, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                text=True, timeout=30, check=True)
        (out / "retry.log").write_text(result.stdout)
        if not result.stdout.endswith(f"{guid} {material.name}\n") or sidecar.read_text() != meta:
            raise RuntimeError("retry changed identity")
        if material.read_bytes() != source.read_bytes() or set(assets.iterdir()) != {material, sidecar}:
            raise RuntimeError("retry did not commit exactly the requested bytes")
    if signature != integrate.verify(root, info):
        raise RuntimeError("selection changed during run")
    (out / "result.json").write_text(json.dumps(dict(selection=signature, guid=guid,
        interrupted="context canceled", source_bytes_match=True, sidecar_bytes_match=True,
        no_temporary_files=True), indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
