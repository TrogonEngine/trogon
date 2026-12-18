"""Prepare an A21 Studio fixture and measure software timing without physical playback."""
import argparse
import array
import hashlib
import json
import math
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

import integrate

ROOT = integrate.ROOT
STAGE = ROOT / "integrated"
PROBE = Path(__file__).resolve().parent / "probes/studio_voice/sync_test.go"
RATES = (44100, 48000)
PULSES = range(100, 5000, 250)


def fixture(folder, rate):
    project = folder / "project"
    shutil.copytree(STAGE / "editor-src/character/testdata", project)
    preset = json.loads((project / "mesh.character").read_text())
    line = preset["lines"][0]
    cues = []
    pcm = array.array("h", [0]) * (5 * rate)
    for ms in PULSES:
        start = ms * rate // 1000
        for j in range(rate // 100):
            pcm[start+j] = round(12000 * math.sin(2*math.pi*1000*j/rate))
        cues.extend([dict(at_ns=ms*1000000, viseme="viseme.aa", weight=1), dict(at_ns=(ms+100)*1000000)])
    line.update(text="Twenty timing pulses", audio="audio/pulses.ogg", body=[], length_ns=5000000000,
                script=dict(speech=dict(cues=cues, blend_ns=0)))
    preset.update(lines=[line], weights={})
    (project / "pulse.character").write_text(json.dumps(preset, indent=2)+"\n")
    subprocess.run(["ffmpeg", "-loglevel", "error", "-f", "s16le", "-ar", str(rate), "-ac", "1",
                    "-i", "-", "-c:a", "libvorbis", "-q:a", "5", "-fflags", "+bitexact",
                    project / line["audio"]], input=pcm.tobytes(), check=True)


def measure(trace, rate):
    audio, video = trace["sound_frames"], trace["mesh_frames"]
    if (trace["rate"] != rate or trace["ticks"] != 300 or trace["block_frames"] != 256
            or len(audio) != len(PULSES) or len(video) != len(PULSES)
            or not all(trace[key] is True for key in ("pause", "seek", "loss", "fresh_output_on_replay"))):
        raise ValueError("incomplete Studio test")
    for ms, a, v in zip(PULSES, audio, video):
        expected = ms * rate // 1000
        if abs(a-expected) > rate//100 or abs(v-expected) > rate//60:
            raise ValueError(f"missing or shifted cue at {ms} ms")
    errors = [(a-v)*1000/rate for a, v in zip(audio, video)]
    magnitude = sorted(map(abs, errors))
    return dict(seconds=5, markers=len(errors), block_frames=trace["block_frames"],
                initial_ms=errors[0], drift_ms=errors[-1]-errors[0],
                max_abs_ms=magnitude[-1], p95_abs_ms=magnitude[math.ceil(.95*len(errors))-1])


def run(out):
    manifest = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(STAGE, manifest)
    out.mkdir(parents=True, exist_ok=False)
    for rate in RATES:
        fixture(out / str(rate), rate)
    target = STAGE / "editor-src/studio/probe_pulse_test.go"
    if target.exists():
        raise FileExistsError(target)
    env = dict(os.environ, GOENV="off", CGO_ENABLED="0", GOPROXY="off", GOFLAGS="-buildvcs=false",
               GOWORK=str(STAGE / "go.work"), TROGON_SYNC=str(out))
    with tempfile.TemporaryDirectory() as tmp, (out / "test.log").open("xb") as log:
        overlay = Path(tmp)/"overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(target): str(PROBE)}}))
        subprocess.run(["go", "test", "-overlay", overlay, "-v", "-count=1", "-run", "^TestStudioPulses$",
                        "./editor-src/studio"], cwd=STAGE, env=env, stdout=log, stderr=subprocess.STDOUT,
                       check=True, timeout=180)
    if integrate.verify(STAGE, manifest) != signature:
        raise ValueError("selection changed")
    results = {rate: measure(json.loads((out/str(rate)/"trace.json").read_text()), rate) for rate in RATES}
    files = {str(f.relative_to(out)): hashlib.sha256(f.read_bytes()).hexdigest()
             for f in sorted(out.rglob("*")) if f.is_file()}
    result = dict(selection=signature, physical=False, device="virtual stereo callback", rates=results,
                  sha256=files, probe=hashlib.sha256(PROBE.read_bytes()).hexdigest())
    (out/"result.json").write_text(json.dumps(result, indent=2)+"\n")
    print(results)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
