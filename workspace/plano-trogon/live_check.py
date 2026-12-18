"""Exercise the isolated companions through the same preview pipe as Studio."""
import argparse
import json
import os
from pathlib import Path
import select
import struct
import subprocess
import tempfile
import time

import integrate
import live

WIDTH, HEIGHT = 640, 360
# USB positions from core/contracts/platform. A press and release both reach
# the next tick, so a single request can exercise each control.
KEYS = {"C": 6, "M": 16, "R": 21}


def children(pid):
    result = set()
    for task in Path(f"/proc/{pid}/task").glob("*/children"):
        try:
            result.update(map(int, task.read_text().split()))
        except FileNotFoundError:
            continue  # a Go thread retired
    return result


def receive(stream, count):
    end = time.monotonic()+5
    data = bytearray()
    while len(data) < count:
        if not select.select([stream], [], [], max(0, end-time.monotonic()))[0]:
            raise TimeoutError("preview stopped responding")
        block = os.read(stream.fileno(), count-len(data))
        if not block:
            raise ValueError("preview exited during frame")
        data.extend(block)
    return data


def frame(app, seq, key, expected):
    time.sleep(.025)  # allow a fixed tick between input edges
    events = b""
    if key:
        events = b"".join(struct.pack("<BBBHff", kind, 0, 0, KEYS[key], 0, 0) for kind in (1, 2))
    header = struct.pack("<5I", 0x31464754, seq, WIDTH, HEIGHT, 2 if key else 0)
    app.stdin.write(header + struct.pack("<IIIQQQ", 0, 0, 0, 0, 0, 0) + events)
    app.stdin.flush()
    if receive(app.stdout, len(header)) != header:
        raise ValueError("bad frame response")
    report_size, = struct.unpack("<I", receive(app.stdout, 4))
    if not 0 < report_size <= 192 << 10:
        raise ValueError(f"invalid plugin report size: {report_size}")
    workers = json.loads(receive(app.stdout, report_size))
    if [w["ID"] for w in workers] != ["flight.Teal", "flight.Amber"]:
        raise ValueError("wrong workers reported")
    if [w["PID"] != 0 for w in workers] != list(expected):
        raise ValueError(f"unexpected worker state: {workers}")
    # Exclude the two status swatches above the play area.
    scene = receive(app.stdout, WIDTH*HEIGHT*4)[80*WIDTH*4:]
    present = [bytes(rgb) in scene for rgb in [(65, 225, 200, 255), (255, 186, 63, 255), (255, 97, 62, 255)]]
    if present != [*expected, True]:
        raise ValueError(f"frame {seq}, key {key}, unexpected birds {present}")
    return children(app.pid)


def virtual_limit(pid):
    import resource
    soft, hard = resource.prlimit(pid, resource.RLIMIT_AS)
    if soft != hard or hard <= 0 or hard % (1 << 20):
        raise ValueError(f"invalid virtual limits for {pid}: {soft}, {hard}")
    return hard >> 20


def exercise(exe, steps, ceilings):
    history = []
    with subprocess.Popen(["/usr/bin/prlimit", "--as=2147483648:2147483648", "--", exe],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, bufsize=0) as app:
        try:
            previous = set()
            for seq, (key, teal, amber) in enumerate(steps, 1):
                now = frame(app, seq, key, [teal, amber])
                if len(now) != teal+amber or (seq > 1 and not (now <= previous or previous <= now)):
                    raise ValueError(f"unexpected child turnover at {seq}: {previous} to {now}")
                actual = {pid: virtual_limit(pid) for pid in sorted(now)}
                expected = [cap for cap, present in zip(ceilings, (teal, amber)) if present]
                if sorted(actual.values()) != sorted(expected) or virtual_limit(app.pid) != 2048:
                    raise ValueError(f"wrong virtual limits on frame {seq}: {actual}")
                history.append(dict(frame=seq, key=key, teal=teal, amber=amber, children=sorted(now),
                                    virtual_mib=actual))
                previous = now
            app.stdin.close()
            if app.wait(timeout=5) != 0:
                raise ValueError("preview shutdown failed")
            if any(Path(f"/proc/{pid}").exists() for pid in previous):
                raise ValueError("companion still present after shutdown")
        finally:
            if app.poll() is None:
                app.kill()
    return dict(preview=app.pid, frames=history)


def reload_amber(exe, tmp, env):
    """Exercise real saves without X11. A replacement can exceed RSS while restoring."""
    source = tmp / "Amber/main.go"
    code = source.read_text()
    restore = "bird.ticks = binary.LittleEndian.Uint64(data)"
    allocation = code.split("case exceed:", 1)[1].split("case fly:", 1)[0]
    log = tmp / "reload.jsonl"
    builds = tmp / "builds"
    builds.mkdir()
    history = []
    seq = 0
    with subprocess.Popen(["/usr/bin/prlimit", "--as=2147483648:2147483648", "--", exe],
                          env=dict(env, TMPDIR=str(builds)), stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, bufsize=0) as app:
        def tick():
            nonlocal seq
            seq += 1
            return frame(app, seq, "", [True, True])

        try:
            initial = tick()
            caps = {virtual_limit(pid): pid for pid in initial}
            if len(initial) != 2 or sorted(caps) != [1536, 1792]:
                raise ValueError(f"unexpected initial workers: {caps}")
            for index, edit in enumerate((code.replace(restore, allocation + restore),
                                          code.replace("ticks += 1", "ticks += 5"))):
                # Editors commonly save by renaming a temporary file.
                start = time.monotonic()
                draft = source.with_suffix(".tmp")
                draft.write_text(edit)
                draft.replace(source)
                while True:
                    current = tick()
                    if caps[1536] not in current:
                        raise ValueError("reload interrupted Teal")
                    lines = log.read_text().splitlines() if log.exists() else []
                    if len(lines) > index:
                        event = json.loads(lines[index])
                        break
                    if time.monotonic() - start > 20:
                        raise TimeoutError(f"no replacement result: {lines}")
                elapsed = time.monotonic() - start
                # The retirement of the old worker runs outside the frame.
                for _ in range(50):
                    current = tick()
                    if len(current) == 2:
                        break
                if (len(current) != 2 or caps[1536] not in current or event["Name"] != "Amber"
                        or sorted(virtual_limit(pid) for pid in current) != [1536, 1792]
                        or event["MaxResidentBytes"] != 32 << 20):
                    raise ValueError(f"lost sibling or budget: {current} {event}")
                if index == 0:
                    if current != initial or "resident memory budget exceeded" not in event["Problem"]:
                        raise ValueError(f"bad replacement displaced Amber: {event}")
                elif (current == initial or event["Problem"] or event["Generation"] != 1
                      or event["Before"] <= history[0]["Before"] or event["After"] != event["Before"] + 5):
                    raise ValueError(f"Amber lost its counter or previous budget: {event}")
                history.append(dict(event, elapsed=elapsed, frame=seq, workers=sorted(current)))
            app.stdin.close()
            if app.wait(timeout=5) or any(Path(f"/proc/{pid}").exists() for pid in current):
                raise ValueError("preview or worker survived shutdown")
            if list(builds.glob("trogon-plugin-*")):
                raise ValueError("temporary worker build survived shutdown")
        finally:
            if app.poll() is None:
                app.kill()
    return dict(preview=app.pid, initial=sorted(initial), events=history)


def run(out):
    root = integrate.ROOT/"integrated"
    info = json.loads((integrate.ROOT/"output/integration/E02/air.json").read_text())
    revision = integrate.verify(root, info)
    env = dict(os.environ, GOPROXY="off", GOENV="off", GOFLAGS="-buildvcs=false")
    with tempfile.TemporaryDirectory() as name:
        tmp = Path(name)
        _, _, game = live.prepare(root, tmp, env, plugins=True)
        exe = tmp/"flight"
        def check(limits, steps, ceilings=live.DEFAULT_VM):
            (game/"budgets.go").write_text(live.budget_source(*limits, *ceilings))
            subprocess.run(["go", "build", "-o", exe, "."], cwd=game, env=env, check=True)
            return dict(exercise(exe, steps, ceilings), limits_mib=limits, ceilings_mib=ceilings)

        crash = [("", True, True), ("C", False, True), ("", False, True), ("R", True, True)]
        over = [("M", True, False), ("", True, False), ("R", True, True)]
        # A fresh Amber must still be subject to its original limit.
        result = check(live.DEFAULT_BUDGETS, crash + over + over)
        result["independent_vm"] = check(live.DEFAULT_BUDGETS, crash + over + over, (1536, 1792))
        # An address space too small for the Go runtime must not take the
        # healthy sibling down, even on a second launch.
        result["vm_start"] = check(live.DEFAULT_BUDGETS,
                                   [(key, True, False) for key in ("", "R", "")], (1536, 64))
        # Repeat after raising only Amber's budget. The same command must
        # leave both companions alive, including when R follows it.
        raised = (live.DEFAULT_BUDGETS[0], 96)
        result["raised"] = check(raised, crash + [("M", True, True), ("", True, True), ("R", True, True)])
        # One MiB is smaller than the Go service at startup. Even a failed
        # retry must leave the other service and player running.
        for name, limits, teal, amber in [
                ("teal_start", (1, 32), False, True),
                ("amber_start", (64, 1), True, False),
                ("both_start", (1, 1), False, False)]:
            result[name] = check(limits, [(key, teal, amber) for key in ("", "", "R", "")])
        (game/"budgets.go").write_text(live.budget_source(64, 32, 1536, 1792))
        subprocess.run(["go", "build", "-o", exe, "."], cwd=game, env=env, check=True)
        result["reload"] = reload_amber(exe, tmp, env)
    if revision != integrate.verify(root, info):
        raise ValueError("build changed during preview")
    with out.open("x") as stream:
        json.dump(dict(result, selection=revision), stream, indent=2)
        stream.write("\n")
    print("Crash, restart, repeated RSS overflow, independent virtual limits, raised budget, four startup cases and stateful worker reload passed.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out)
