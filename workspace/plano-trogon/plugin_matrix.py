"""Record real TGP1 example traffic and interrupt the first movement reply."""
import argparse
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile

import integrate


def check(ok, reason):
    if not ok:
        raise ValueError(reason)


def read(stream, size):
    check(0 <= size <= 1 << 20, "oversized frame")
    data = stream.read(size)
    check(len(data) == size, "short frame")
    return data


def relay(exe, result, interrupt):
    """Forward bytes between the unmodified SDK host and example executable."""
    frames = []
    with subprocess.Popen([exe], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as child:
        try:
            while True:
                request = read(sys.stdin.buffer, 16)
                magic, seq, op, size = struct.unpack("<4sIII", request)
                check(magic == b"TGP1" and seq == len(frames) + 1, "bad request")
                payload = read(sys.stdin.buffer, size)
                child.stdin.write(request + payload)
                child.stdin.flush()
                response = read(child.stdout, 16)
                magic, echo, status, length = struct.unpack("<4sIII", response)
                check((magic, echo, status) == (b"TGP1", seq, 0), "bad reply")
                cut = interrupt and op == 3
                check(not cut or length > 1, "need multiple agents to test truncation")
                body = read(child.stdout, 1 if cut else length)
                frames.append(dict(seq=seq, op=op, request=payload.hex(), length=length, reply=body.hex()))
                sys.stdout.buffer.write(response + body)
                sys.stdout.buffer.flush()
                if cut:
                    child.kill()
                    break
                if op == 1:
                    break
            exit_code = child.wait(timeout=1)
            Path(result).write_text(json.dumps(dict(exit_code=exit_code, frames=frames)))
        finally:
            if child.poll() is None:
                child.kill()
                child.wait()


def exercise(temp, host, exe, interrupt):
    wrapper = temp / "relay"
    result = temp / ("interrupted" if interrupt else "complete")
    wrapper.write_text(
        f"#!{sys.executable} -B\nimport sys\nsys.path.insert(0, {str(Path(__file__).resolve().parent)!r})\n"
        f"from plugin_matrix import relay\nrelay({str(exe)!r}, {str(result)!r}, {interrupt})\n")
    wrapper.chmod(0o700)
    proc = subprocess.run([host, wrapper], capture_output=True, text=True, timeout=10)
    report = json.loads(result.read_text())
    report.update(stdout=proc.stdout.strip(), stderr=proc.stderr.strip(), host_exit=proc.returncode)
    if interrupt:
        check(proc.returncode == 1 and not proc.stdout and "operation 3: unexpected EOF" in proc.stderr, report)
        check(report["exit_code"] < 0 and len(report["frames"]) == 3, report)
    else:
        check(proc.returncode == report["exit_code"] == 0, report)
        check(report["stdout"] == "ticks=13 stranded=1 fields built=1 reused=12", report)
        check([f["op"] for f in report["frames"]] == [0, 2] + [3] * 13 + [4, 1], report)
    return report


def run(out, budgets=False):
    root = integrate.ROOT / "integrated"
    info = json.loads((integrate.ROOT / "output/integration/E02/air.json").read_text())
    report = dict(selection=integrate.verify(root, info), examples={})
    env = dict(os.environ, GOWORK=str(root / "go.work"), GOENV="off", GOPROXY="off",
               GOFLAGS="-buildvcs=false", CGO_ENABLED="0")
    with tempfile.TemporaryDirectory() as tmp:
        temp = Path(tmp)
        host = temp / "host"
        def build(cmd):
            subprocess.run(cmd, cwd=root / "trogon/plugin", env=env, check=True, timeout=120)
        build(["go", "build", "-o", host, "./examples/host"])
        baseline = None
        for name, cmd in {
            "go": ["go", "build", "-o", temp / "go", "./examples/go"],
            "rust": ["rustc", "--edition=2021", "examples/rust/main.rs", "-o", temp / "rust"],
            "cpp": ["c++", "-std=c++17", "examples/cpp/main.cpp", "-o", temp / "cpp"],
        }.items():
            if not shutil.which(cmd[0]):
                report["examples"][name] = dict(status="compiler unavailable")
                continue
            build(cmd)
            with tempfile.TemporaryDirectory(dir=tmp) as folder:
                normal = exercise(Path(folder), host, temp / name, False)
                failure = exercise(Path(folder), host, temp / name, True)
            if baseline is None:
                baseline = normal["frames"]
            check(normal["frames"] == baseline, f"{name} differs from reference")
            check(failure["frames"][:2] == baseline[:2] and
                  failure["frames"][2] == dict(baseline[2], reply=baseline[2]["reply"][:2]),
                  "unexpected interrupted sequence")
            report["examples"][name] = dict(status="passed", complete=normal, interrupted=failure)
        if budgets and all(e["status"] == "passed" for e in report["examples"].values()):
            probe = Path(__file__).resolve().parent / "probes/plugin_budgets.go"
            paths = [temp / name for name in report["examples"]]
            data = subprocess.check_output(["go", "run", probe, *paths], cwd=root / "trogon/plugin",
                                           input=json.dumps(baseline), text=True, env=env, timeout=120)
            report["resident"] = json.loads(data)
            check(report["resident"].keys() == report["examples"].keys(), "missing resident sample")
            for name, (rss, vm) in {"go": (128, 2048), "rust": (96, 512), "cpp": (64, 256)}.items():
                sample = report["resident"][name]
                check(sample["Budget"] == rss << 20 and sample["AddressSpace"] == vm << 20
                      and sample["Calls"] == 15, f"{name}: wrong budget or incomplete replay")
    check(integrate.verify(root, info) == report["selection"], "workspace changed")
    report["passed"] = all(e["status"] == "passed" for e in report["examples"].values())
    with out.open("x") as stream:
        json.dump(report, stream, indent=2)
        stream.write("\n")
    return report["passed"]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("--budgets", action="store_true", help="also run the three services together with Linux memory limits")
    args = parser.parse_args()
    raise SystemExit(0 if run(args.output, args.budgets) else 1)
