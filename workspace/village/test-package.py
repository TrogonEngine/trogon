"""Exercise trusted, extracted Pineford Linux executables without a display or asset checkout."""
import argparse
import base64
from contextlib import contextmanager
from hashlib import sha256
import json
import os
from pathlib import Path
import select
import struct
import subprocess
import tempfile


class Session:
    def __init__(self, proc):
        self.proc = proc
        self.seq = 0

    def call(self, method, params):
        self.seq += 1
        line = dict(jsonrpc="2.0", id=self.seq, method=method, params=params)
        print(json.dumps(line), file=self.proc.stdin, flush=True)
        if not select.select([self.proc.stdout], [], [], 30)[0]:
            raise TimeoutError(method)
        response = json.loads(self.proc.stdout.readline())
        assert response["id"] == self.seq and response["jsonrpc"] == "2.0", response
        return response["result"]

    def play(self, op, *, fail=False, **args):
        result = self.call("tools/call", dict(name="pineford", arguments=dict(op=op, **args)))
        assert result.get("isError", False) == fail, (op, result)
        part = result["content"][0]
        if fail:
            return part["text"]
        if op == "map":
            data = base64.b64decode(part["data"], validate=True)
            assert data[:8] == b"\x89PNG\r\n\x1a\n" and struct.unpack(">II", data[16:24]) == (160, 160)
            return len(data)
        return json.loads(part["text"])

    def memory_kib(self):
        status = Path("/proc", str(self.proc.pid), "status").read_text()
        return int(next(line.split()[1] for line in status.splitlines() if line.startswith("VmRSS:")))


@contextmanager
def session(exe, cwd, *args):
    env = {"HOME": str(cwd), "GOMAXPROCS": "2", "GOMEMLIMIT": "96MiB"}
    proc = subprocess.Popen([exe, "-agent-lite", *args], cwd=cwd, stdin=subprocess.PIPE,
                            stdout=subprocess.PIPE, text=True, env=env)
    try:
        client = Session(proc)
        hello = client.call("initialize", {"protocolVersion": "2025-06-18"})
        assert "tools" in hello["capabilities"]
        print('{"jsonrpc":"2.0","method":"notifications/initialized"}', file=proc.stdin, flush=True)
        yield client
        proc.stdin.close()
        assert proc.wait(timeout=10) == 0
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()
        proc.stdout.close()
        proc.stdin.close()


def verify(package, root):
    if not __debug__:
        raise RuntimeError("run with Python assertions enabled")
    for row in (package/"SHA256SUMS").read_text().splitlines():
        digest, name = row.split()
        assert sha256((package/name).read_bytes()).hexdigest() == digest
    agent, player = package/"pineford-agent", package/"pineford"
    switches = ["-routines", "-roam", "-errands", "-drops"]
    results = []
    for mask in range(16):
        slot = root / f"campaign-{mask}.save"
        args = [s for i, s in enumerate(switches) if mask & (1 << i)] + ["-slot", slot.name]
        with session(agent, root, *args) as c:
            state = c.play("state")
            assert len(state["residents"]) == (4 if mask & 7 else 0)
            assert len(state["items"]) == (2 if mask & 8 else 0)
            if mask & 4:
                assert c.play("talk")["errands"][0]["From"] == "NIA"
            if mask & 8:
                c.play("drop")
                c.play("select")
                c.play("drop")
            c.play("walk", target="landmark/1")
            if mask & 1:
                c.play("alarm")
            if mask & 7:
                c.play("wait")
            saved = c.play("save")
            assert saved["save_sha256"] == sha256(slot.read_bytes()).hexdigest()
            if mask == 8:
                assert saved["seconds"] == 0
            if mask & 8:
                assert all(it["Holder"] == "" for it in saved["items"])
        with session(player, root, *args, "-resume") as c:
            restored = c.play("state")
            assert restored["save_sha256"] == saved["save_sha256"]
            for key in ("seconds", "player", "residents", "items", "errands", "coins"):
                assert restored[key] == saved[key], (mask, key)
            if mask & 4:
                target = restored["errands"][0]["To"]
                for _ in range(12):
                    c.play("walk", target=target)
                    if c.play("talk")["coins"] == 1:
                        break
                else:
                    raise AssertionError(f"unreachable recipient in campaign {mask}")
            if mask & 8:
                c.play("walk", target="hub")
                items = {i["ID"]: i["Holder"] for i in c.play("pickup")["items"]}
                assert items == {"LANTERN": "", "HAMMER": "@player"}
                c.play("walk", target="landmark/2")
            after = c.play("save")
        with session(agent, root, *args, "-resume") as c:
            assert c.play("state")["save_sha256"] == after["save_sha256"]
            if mask & 8:
                back = c.play("walk", target="hub")
                assert {i["ID"]: i["Holder"] for i in back["items"]} == items
                assert all(i["Holder"] == "@player" for i in c.play("pickup")["items"])
                c.play("load")
            if mask == 15:
                valid = slot.read_bytes()
                slot.write_bytes(valid[:32])
                c.play("load", fail=True)
                c.play("save", fail=True)
                assert slot.read_bytes() == valid[:32]
                assert c.play("state")["save_sha256"] == after["save_sha256"]
                slot.write_bytes(valid)
        results.append({"mask": mask, "saved": saved["save_sha256"], "final": after["save_sha256"]})
    slot = root/"campaign-15.save"
    valid = slot.read_bytes()
    for switches in (["-drops"], ["-all", "-seed", "26"]):
        with session(agent, root, *switches, "-slot", slot.name) as c:
            c.play("load", fail=True)
            c.play("save", fail=True)
            assert slot.read_bytes() == valid
    custom = ["-all", "-schedule", str(package/"schedule.json"), "-slot", "custom.save"]
    with session(agent, root, *custom) as c:
        assert c.play("offer")["offer"]["From"] == "NIA"
        assert c.play("decline")["offer"] is None
        c.play("close", target="landmark/0")
        c.play("walk", target="landmark/0", fail=True)
        custom_save = c.play("save")
    with session(player, root, *custom, "-resume") as c:
        assert c.play("state")["save_sha256"] == custom_save["save_sha256"]
        assert c.play("state")["closed"] == ["landmark/0"]
        c.play("open", target="landmark/0")
        c.play("walk", target="landmark/0")
    samples = {}
    for name, exe in (("agent", agent), ("player", player)):
        with session(exe, root, "-all", "-agent-fps", "1") as c:
            c.play("step", ticks=600)
            idle = c.memory_kib()
            size = c.play("map")
            assert "rate limit" in c.play("map", fail=True)
            samples[name] = dict(bytes=exe.stat().st_size, idle_kib=idle, map_kib=c.memory_kib(), png_bytes=size)
    print(json.dumps(dict(campaigns=results, samples=samples), indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("package", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        verify(args.package.resolve(), Path(tmp))
