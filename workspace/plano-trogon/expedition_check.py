"""Test Pine Crossing through Studio's preview pipe on Linux."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import signal
import struct
import subprocess
import tempfile
import time

import expedition
import integrate
from live_check import children, receive, virtual_limit


def check(app, tmp):
    seq = 0
    history = {}
    width, height = 640, 360
    # fit() centres 25 x 15 tiles of 19 px at this resolution.
    x, y, size = 82, 31, 19

    def frame(key=None, cell=None, command=bytes(36)):
        nonlocal seq
        time.sleep(.025)
        seq += 1
        events = []
        if cell:
            px, py = cell
            events.append((4, 1, 0, 0, x + size*px + 9, y + size*py + 9))
            events.extend((kind, 1, 0, 0, 0, 0) for kind in (1, 2))
        if key:
            events.extend((kind, 0, 0, key, 0, 0) for kind in (1, 2))
        header = struct.pack("<5I", 0x31464754, seq, width, height, len(events))
        app.stdin.write(header + command + b"".join(struct.pack("<BBBHff", *e) for e in events))
        app.stdin.flush()
        if receive(app.stdout, len(header)) != header:
            raise ValueError("invalid frame header")
        n, = struct.unpack("<I", receive(app.stdout, 4))
        if not 0 < n <= 192 << 10:
            raise ValueError("invalid report length")
        rows = json.loads(receive(app.stdout, n))
        if [r["ID"] for r in rows] != ["trail.forest", "trail.scout"]:
            raise ValueError(rows)
        pixels = receive(app.stdout, width*height*4)[4*width*y:4*width*(y+15*size)]
        if bytes.fromhex("e74738ff") not in pixels or bytes.fromhex("ef5727ff") not in pixels:
            raise ValueError("missing courier or flag")
        return rows, hashlib.sha256(pixels).hexdigest()

    def record(stage, result):
        rows, digest = result
        history[stage] = dict(frame=seq, pid=app.pid, workers=rows, board=digest)
        return [w["PID"] for w in rows], digest

    def wait(stage, condition):
        deadline = time.monotonic()+20
        while True:
            result = frame()
            if condition(*result):
                return record(stage, result)
            if time.monotonic() > deadline:
                raise TimeoutError(f"{stage} timed out {result}")

    initial, board = record("paused", frame(44))  # Space
    if set(initial) != children(app.pid) or len(set(initial)) != 2:
        raise ValueError("workers were not isolated")
    if [virtual_limit(pid) for pid in initial] != [1536, 1536] or virtual_limit(app.pid) != 2048:
        raise ValueError("wrong virtual memory limits")
    if [r["ResidentLimit"] >> 20 for r in history["paused"]["workers"]] != [64, 48]:
        raise ValueError("wrong resident limits")
    # Ask Studio's worker controller for a replacement whose RSS budget
    # is smaller than a single page. Only the proposed process should fail.
    frame(command=struct.pack("<IIIQQQ", 2, 2, initial[1], 0, 1, 1536 << 20))
    limited = wait("over-budget", lambda r, _: "resident memory budget exceeded" in r[1]["Problem"])
    if limited != (initial, board) or history["over-budget"]["workers"][1]["ResidentLimit"] != 48 << 20:
        raise ValueError("unsuccessful budget change escaped the candidate")
    forest = tmp / "forest/main.go"
    source = forest.read_text()
    forest.write_text(source.replace("density = 225", "density = 1001"))
    rejected = wait("rejected", lambda r, _: "density" in r[0]["Problem"])
    if rejected != (initial, board):
        raise ValueError("invalid forest displaced a valid board")
    forest.write_text(source.replace("density = 225", "density = 0"))
    cleared, bridge = wait("cleared", lambda r, _: r[0]["Generation"] == 1)
    if cleared[0] == initial[0] or cleared[1] != initial[1] or bridge == board:
        raise ValueError("forest replacement did not change just the forest")
    scout = tmp / "scout/main.go"
    source = scout.read_text()
    # A valid service returning an empty JSON path must still fail validation.
    empty = 'func(op uint32, _ []byte) ([]byte, error) { if op == trail.Route { return []byte("[]"), nil }; return nil, nil }'
    scout.write_text(source.replace("trail.Navigator(marshCost)", empty))
    if wait("bad-route", lambda r, _: "incomplete route" in r[1]["Problem"]) != (cleared, bridge):
        raise ValueError("an empty path displaced the usable route")
    scout.write_text(source.replace("marshCost = 12", "marshCost = 1"))
    shortcut, wading = wait("shortcut", lambda r, _: r[1]["Generation"] == 1)
    if shortcut[0] != cleared[0] or shortcut[1] == cleared[1] or wading == bridge:
        raise ValueError("expected the scout to change the route")
    routed, clicked = record("clicked", frame(cell=(20, 10)))
    if routed != shortcut or clicked == wading:
        raise ValueError("mouse dispatch failed")
    # Only terminate the test preview's own accepted process.
    fd = os.pidfd_open(routed[1])
    try:
        if routed[1] not in children(app.pid):
            raise ValueError("scout left the test process tree")
        signal.pidfd_send_signal(fd, signal.SIGKILL)
    finally:
        os.close(fd)
    stopped = wait("scout-exit", lambda r, _: not r[1]["PID"])
    if stopped != ([routed[0], 0], clicked) or record("reroll-rejected", frame(17)) != stopped:
        raise ValueError("lost cached route or healthy sibling")
    frame(44)
    wait("walking", lambda r, digest: not r[1]["PID"] and digest != clicked)
    restarted, _ = record("restarted", frame(21))  # R
    if restarted[0] != routed[0] or restarted[1] in (0, routed[1]):
        raise ValueError("restart affected the wrong service")
    _, before = record("paused-again", frame(44))
    ids, after = record("new-seed", frame(17))
    if before == after or ids != restarted:
        raise ValueError("seed change failed")
    frame(command=struct.pack("<IIIQQQ", 2, 2, ids[1], 1, 32 << 20, 1792 << 20))
    tuned, current = wait("limits", lambda r, _: r[1]["Generation"] == 2)
    workers = history["limits"]["workers"]
    if (current != after or tuned[0] != ids[0] or tuned[1] == ids[1]
            or [w["ResidentLimit"] >> 20 for w in workers] != [64, 32]
            or [virtual_limit(pid) for pid in tuned] != [1536, 1792]):
        raise ValueError("limits did not follow the selected worker")
    return history


def run(root, out):
    env = dict(os.environ, GOFLAGS="-buildvcs=false")
    with tempfile.TemporaryDirectory() as folder:
        tmp = Path(folder)
        _, _, game = expedition.prepare(root, tmp, env)
        exe = tmp / "courier"
        subprocess.run(["go", "build", "-mod=readonly", "-o", exe, "."], cwd=game, env=env, check=True)
        with subprocess.Popen(["/usr/bin/prlimit", "--as=2147483648:2147483648", "--", exe],
                              env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, bufsize=0) as app:
            try:
                history = check(app, tmp)
            finally:
                app.stdin.close()
                try:
                    app.wait(timeout=8)
                except subprocess.TimeoutExpired:
                    app.kill()
                    raise
        if app.returncode or any(Path(f"/proc/{w['PID']}").exists() for stage in history.values() for w in stage["workers"] if w["PID"]):
            raise ValueError("unclean preview shutdown")
        out.write_text(json.dumps(history, indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    run(args.root.resolve(), args.out)
