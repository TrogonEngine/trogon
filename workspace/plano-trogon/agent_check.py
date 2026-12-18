"""Exercise the lightweight MCP launcher from a verified integration checkout."""

import base64
import json
import os
from pathlib import Path
import struct
import subprocess
import tempfile

LAUNCHER = Path(__file__).resolve().parents[1] / "integrated/trogon/tools/agent-lite.sh"


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def exercise(fps):
    with tempfile.TemporaryDirectory() as temp:
        env = dict(os.environ, TMPDIR=temp)
        with subprocess.Popen(["bash", LAUNCHER, str(fps)], stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE, text=True, env=env) as proc:
            def call(i, method, **args):
                group, op = method.split(".")
                params = dict(name=group, arguments=dict(op=op, world="ws:play", **args))
                req = dict(jsonrpc="2.0", id=i, method="tools/call", params=params)
                print(json.dumps(req), file=proc.stdin, flush=True)
                reply = json.loads(proc.stdout.readline())
                check(reply.get("id") == i, "wrong MCP response id")
                result = reply["result"]
                for part in result["content"]:
                    if part["type"] == "image":
                        png = base64.b64decode(part["data"], validate=True)
                        check(png[:8] == b"\x89PNG\r\n\x1a\n", "expected a PNG")
                        return struct.unpack(">II", png[16:24])
                return json.loads(result["content"][0]["text"])

            try:
                check("code" not in call(1, "world.create", seed=4), "world creation failed")
                check(call(2, "sim.step", ticks=120)["tick"] == 120, "step failed")
                check("code" not in call(3, "viewport.describe"), "description failed")
                capture = call(4, "viewport.capture")
                if fps:
                    check(capture == (320, 180), f"unexpected capture {capture}")
                else:
                    check(capture.get("code") == "denied", "unexpected capture access")
                check(call(5, "sim.step", ticks=1)["tick"] == 121, "could not resume")
            finally:
                proc.stdin.close()
                try:
                    status = proc.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    proc.terminate()
                    raise
            check(status == 0, "launcher failed")
        check(not list(Path(temp).glob("trogon-agent.*")), "launcher files left behind")
    print(f"Passed {fps} FPS, 121 ticks, scene description, capture policy and shutdown")


if __name__ == "__main__":
    for rate in (0, 1):
        exercise(rate)
