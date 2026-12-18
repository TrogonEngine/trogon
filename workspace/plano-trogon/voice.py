"""Measure the crowd voice and face on a virtual 48 kHz sound card."""
import argparse
import collections
import hashlib
import itertools
import json
import math
import os
from pathlib import Path
import subprocess
import tempfile
import wave

import integrate

ROOT = integrate.ROOT
STAGE = ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/voice/line_test.go"
PKG = "trogon/cmd/internal/crowd"
MODES = ("regular", "uneven", "paused")
BYTES_PER_MS = 48*2*2  # stereo, signed 16-bit


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def selection():
    info = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    return integrate.verify(STAGE, info)


def measure(trace, pcm):
    rows, markers = trace["Samples"], trace["Markers"]
    if not rows or len(pcm) != len(rows)*BYTES_PER_MS or not any(pcm):
        raise ValueError("incomplete or silent recording")
    # The transition to walking can occur in the same frame as the last
    # speech tick. Require the full line and account for any undrawn ticks.
    ticks = trace.get("SpeechTicks", rows[-1]["Cursor"])
    missing = ticks - rows[-1]["Cursor"]
    if (not rows[0]["Frame"] or ticks != 398 or rows[-1]["AudioUS"] < 6_610_000
            or not 0 <= missing < trace.get("FinalAdvance", 1) <= 6):
        raise ValueError("incomplete speech")
    if (collections.Counter(m["Kind"] for m in markers) != {"lip": 47, "stress": 8, "phrase": 4}
            or len({(m["Kind"], m["US"]) for m in markers}) != len(markers)):
        raise ValueError("invalid marker list")
    for i, row in enumerate(rows):
        if not 0 <= row["MouthMM"] <= 50 or not 0 <= row["AudioUS"] <= 6_620_000:
            raise ValueError("invalid mouth or audio sample")
        if i:
            prev = rows[i-1]
            if row["Cursor"] < prev["Cursor"] or (not row["Frame"] and any(
                    row[k] != prev[k] for k in ("Cursor", "MouthMM", "Paused"))):
                raise ValueError("invalid frame sequence")
    if max(r["MouthMM"] for r in rows) < 20:
        raise ValueError("speaker did not open their mouth")
    pauses = []
    for paused, group in itertools.groupby(enumerate(rows), lambda pair: pair[1]["Paused"]):
        if not paused:
            continue
        indices = [i for i, _ in group]
        begin, end = indices[0], indices[-1]+1
        if (not begin or end == len(rows) or any(rows[i]["Cursor"] != rows[begin-1]["Cursor"]
                                                 for i in indices)):
            raise ValueError("pose changed during pause or never resumed")
        pauses.append(dict(start_ms=begin, length_ms=len(indices),
            rewinds=sum(rows[i]["AudioUS"] < rows[i-1]["AudioUS"] for i in indices),
            silent=not any(pcm[(begin+20)*BYTES_PER_MS:end*BYTES_PER_MS]),
            held=len({rows[i]["AudioUS"] for i in indices[20:]}) == 1))
    events = []
    for marker in sorted(markers, key=lambda m: m["US"]):
        us = marker["US"]
        # Each row records the pose at the start of a 1 ms callback and
        # the stream position immediately after mixing that callback.
        face = next((i for i, r in enumerate(rows) if r["Cursor"]*1_000_000 >= 60*us), None)
        audio = next((i+1 for i, r in enumerate(rows) if r["AudioUS"] >= us), None)
        if not 0 < us < 6_620_000 or face is None or audio is None or not rows[face]["Frame"]:
            raise ValueError("unobserved marker")
        events.append(dict(kind=marker["Kind"], line_us=us, face_ms=face, audio_ms=audio,
                           lag_ms=face-audio, mouth_mm=rows[face]["MouthMM"]))
    offsets = sorted(abs(m["lag_ms"]) for m in events)
    return dict(duration_ms=len(rows), pauses=pauses, events=events,
                p95_ms=offsets[math.ceil(.95*len(offsets))-1], maximum_ms=offsets[-1])


def check(mode, stats):
    pauses = stats["pauses"]
    if len(pauses) != (3 if mode == "paused" else 0) or any(
            p["length_ms"] != 300 or p["rewinds"] or not p["silent"] or not p["held"] for p in pauses):
        raise ValueError("pause did not hold in silence")
    # Limits for these fixed schedules, including 90 ms frames in the uneven run.
    if stats["maximum_ms"] > (95 if mode == "uneven" else 34):
        raise ValueError("marker outside the frame tolerance")


def recordings(out):
    for mode in MODES:
        with wave.open(str(out/(mode+".wav")), "wb") as wav:
            wav.setparams((2, 2, 48000, 0, "NONE", "not compressed"))
            wav.writeframes((out/(mode+".pcm")).read_bytes())


def report(out, revision, *, baseline=False):
    log = (out/"probe.log").read_text()
    if "--- FAIL" in log or log.count("--- PASS: TestLineCapture ") != 1:
        raise ValueError("failed speech probe")
    files = ["probe.log"]
    conditions = {}
    markers = None
    for mode in MODES:
        files.extend([mode+s for s in (".json", ".pcm", ".wav")])
        trace = json.loads((out/(mode+".json")).read_text())
        if not baseline and not {"SpeechTicks", "FinalAdvance"} <= trace.keys():
            raise ValueError("missing speech transition")
        if markers is not None and trace["Markers"] != markers:
            raise ValueError("changed markers")
        markers = trace["Markers"]
        pcm = (out/(mode+".pcm")).read_bytes()
        with wave.open(str(out/(mode+".wav")), "rb") as wav:
            if (wav.getparams()[:4] != (2, 2, 48000, len(pcm)//4)
                    or wav.readframes(wav.getnframes()) != pcm):
                raise ValueError("waveform differs from mixer")
        stats = measure(trace, pcm)
        if not baseline:
            check(mode, stats)
        conditions[mode] = stats
    return dict(selection=revision, probe=sha(PROBE), baseline=baseline, conditions=conditions,
                artifacts={f: sha(out/f) for f in files})


def run(out):
    before = selection(), sha(PROBE)
    out.mkdir(exist_ok=False, parents=True)
    target = STAGE / PKG / "probe_line_test.go"
    if target.exists():
        raise ValueError("overlay would replace an existing file")
    env = dict(os.environ, GOENV="off", CGO_ENABLED="0", GOPROXY="off", GOMAXPROCS="5",
               GOFLAGS="-buildvcs=false", GOWORK=str(STAGE / "go.work"), TROGON_LINE_OUT=str(out))
    with tempfile.TemporaryDirectory() as temp, (out/"probe.log").open("xb") as log:
        overlay = Path(temp)/"line.json"
        overlay.write_text(json.dumps({"Replace": {str(target): str(PROBE)}}))
        subprocess.run(["go", "test", "-overlay", overlay, "-count=1", "-v", "-run", "^TestLineCapture$",
                        "./"+PKG], cwd=STAGE, env=env, stdout=log, stderr=subprocess.STDOUT,
                       check=True, timeout=240)
    recordings(out)
    result = report(out, before[0])
    if before != (selection(), sha(PROBE)):
        raise ValueError("speech capture inputs changed")
    (out/"result.json").write_text(json.dumps(result, sort_keys=True, indent=2)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--verify", action="store_true")
    args = parser.parse_args()
    path = args.out.resolve()
    if not args.verify:
        run(path)
    actual = report(path, selection())
    if actual != json.loads((path/"result.json").read_text()):
        raise ValueError("changed speech evidence")
    for name, row in actual["conditions"].items():
        print(name, len(row["events"]), "markers, absolute p95", row["p95_ms"], "ms, maximum", row["maximum_ms"], "ms")
