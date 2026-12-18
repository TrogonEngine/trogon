"""Build a standalone Game UI client and audit its frames, separately from .screen."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

from PIL import Image, ImageColor, ImageDraw, ImageFont

import integrate

BASE = Path(__file__).resolve().parent
ROOT = BASE.parent
GAME = ROOT / "no-replace/gameui"
APP = BASE / "probes/gameui/main.go"


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def sources(root):
    return {
        str(p.relative_to(root)): digest(p)
        for p in sorted(root.rglob("*"))
        if p.is_file() and ".git" not in p.relative_to(root).parts
    }


def contrast(fg, bg):
    def luminance(color):
        def linear(x):
            x /= 255
            return x / 12.92 if x <= 0.04045 else ((x + 0.055) / 1.055) ** 2.4

        r, g, b = map(linear, ImageColor.getrgb(color))
        return 0.2126 * r + 0.7152 * g + 0.0722 * b

    lo, hi = sorted((luminance(fg), luminance(bg)))
    return (hi + 0.05) / (lo + 0.05)


def paint(frame, width, font, negative=False):
    # Game UI leaves text drawing to the host. Measure and render with
    # the same font, positions and physical clips from the Go layout.
    image = Image.new("RGB", (width, 720), "#101a29")
    issues = []
    ratios = {}
    for item in frame["Items"]:
        name = item["ID"]
        if name in (frame["Unreachable"] or []):
            issues.append(dict(reason="focus", widget=name))
        if not item["Text"]:
            continue
        active = name == frame["Focus"]
        fg, bg = ("#112335", "#77e7cc") if active else ("#ecf5ff", "#283b52")
        if negative and active:
            fg = "#72d9c0"
        ratio = contrast(fg, bg)
        ratios[fg + "/" + bg] = round(ratio, 3)
        if ratio < 4.5:
            issues.append(
                dict(
                    reason="contrast",
                    widget=name,
                    foreground=fg,
                    background=bg,
                    ratio=ratio,
                )
            )
        x, y, right, bottom = (
            round(item["Clip"][key]) for key in ("Left", "Top", "Right", "Bottom")
        )
        w, h = right - x, bottom - y
        box = font.getbbox(item["Text"])
        tw, th = box[2] - box[0], box[3] - box[1]
        if tw + 28 > w or th + 12 > h or item["Bounds"] != item["Clip"]:
            issues.append(
                dict(
                    reason="fit",
                    widget=name,
                    text=item["Text"],
                    ink=[tw, th],
                    available=[w, h],
                )
            )
        tile = Image.new("RGB", (w, h), bg)
        ImageDraw.Draw(tile).text(
            ((w - tw) // 2 - box[0], (h - th) // 2 - box[1]),
            item["Text"],
            font=font,
            fill=fg,
        )
        image.paste(tile, (x, y))
    return image, issues, ratios


def audit(routes, out):
    font_path = Path(
        subprocess.check_output(["fc-match", "-f", "%{file}", "Noto Sans"], text=True)
    )
    problems, ratios = [], {}
    checked = 0
    for px in (18, 27):
        font = ImageFont.truetype(str(font_path), px)
        for route in routes["Routes"]:
            if len(route["Trace"]) != 10 or route["GameplayEdges"]:
                raise ValueError("incomplete route or leaked gameplay edge")
            for i, frame in enumerate(route["Trace"]):
                image, errors, pairs = paint(frame, route["Width"], font)
                ratios.update(pairs)
                checked += 1
                name = f"{route['Width']}-{route['Device']}-{int(route['Reduced'])}-{px}-{i}.png"
                if errors or (
                    route["Device"] == "keyboard"
                    and route["Reduced"]
                    and px == 27
                    and i in (0, 2, 4, 5)
                ):
                    image.save(out / name)
                problems.extend(dict(e, capture=name) for e in errors)
    image, expected, _ = paint(routes["Broken"], 960, font, negative=True)
    image.save(out / "negative.png")
    if {(e["widget"], e["reason"]) for e in expected} != {
        ("options", "fit"),
        ("options", "focus"),
        ("resume", "contrast"),
    }:
        raise ValueError(f"wrong diagnostics for negative control {expected}")
    return dict(
        routes=len(routes["Routes"]),
        frames=checked,
        host_font=font_path.name,
        font_sha256=digest(font_path),
        text_pixels=[18, 27],
        minimum_contrast=4.5,
        measured=ratios,
        issues=problems,
        negative_control=dict(capture="negative.png", expected=expected),
    )


def run(out):
    out.mkdir(parents=True, exist_ok=False)
    selected = ROOT / "integrated"
    info = json.loads((ROOT / "output/integration/E02/air.json").read_text())
    signature = integrate.verify(selected, info)
    files = sources(GAME)
    if files != sources(ROOT / "no-replace-branches/gameui"):
        raise ValueError(
            "Game UI checkouts differ, review their sources before choosing"
        )
    env = dict(
        os.environ,
        GOENV="off",
        GOWORK="off",
        GOPROXY="off",
        GONOPROXY="none",
        CGO_ENABLED="0",
        GOFLAGS="-mod=readonly -buildvcs=false",
    )
    with tempfile.TemporaryDirectory() as tmp:
        module = Path(tmp) / "gameui"
        shutil.copytree(GAME, module, ignore=shutil.ignore_patterns(".git"))

        def record(name, *args):
            with (out / name).open("wb") as f:
                subprocess.run(args, env=env, cwd=module, stdout=f, check=True)

        record("module.log", "go", "test", "-count=1", "-v", "./...")
        record("example.log", "go", "run", "./examples/pause")
        record(
            "deps.txt",
            "go",
            "list",
            "-deps",
            "-f",
            "{{if not .Standard}}{{.ImportPath}}{{end}}",
            str(APP),
        )
        imports = (out / "deps.txt").read_text().split()
        if set(imports) != {"github.com/trogonengine/gameui", "command-line-arguments"}:
            raise ValueError(f"unexpected runtime dependencies {imports}")
        binary = Path(tmp) / "hud"
        subprocess.run(
            ["go", "build", "-o", binary, APP], env=env, cwd=module, check=True
        )
        record("routes.json", binary)
        record("repeat.json", binary)
        if (
            digest(out / "routes.json") != digest(out / "repeat.json")
            or sources(module) != files
        ):
            raise ValueError("layout, input trace or module changed")
    data = json.loads((out / "routes.json").read_text())
    report = audit(data, out)
    env.update(
        GOWORK=str(selected / "go.work"),
        GOFLAGS="-buildvcs=false",
        STUDIO_HUD_PNG=str(out / "studio.png"),
    )
    names = ["TestCheck", "TestLocales", "TestExample", "TestDesignLanguages"]
    with (out / "studio.log").open("w") as log:
        subprocess.run(
            [
                "go",
                "test",
                "-v",
                "-count=1",
                "-run",
                "^(" + "|".join(names) + ")$",
                "./editor-src/uiscreen",
                "./editor-src/studio",
            ],
            cwd=selected,
            env=env,
            stdout=log,
            check=True,
        )
    if (
        any(
            "--- PASS: " + name + " " not in (out / "studio.log").read_text()
            for name in names
        )
        or not (out / "studio.png").is_file()
    ):
        raise ValueError("missing Studio evidence")
    if integrate.verify(selected, info) != signature or files != sources(GAME):
        raise ValueError("sources changed during audit")
    result = dict(
        gameui=dict(
            report,
            rejected=data["Rejected"],
            dependencies=imports,
            source=str(GAME.relative_to(ROOT)),
            version=(GAME / "VERSION").read_text().strip(),
            files=files,
            example_sha256=digest(APP),
        ),
        studio=dict(
            selection=signature,
            tests=names,
            scope="Studio .screen fit and locale checks only",
        ),
    )
    (out / "result.json").write_text(json.dumps(result, indent=2) + "\n")
    if report["issues"]:
        raise ValueError(f"layout failures in {out / 'result.json'}")
    print(report)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    run(parser.parse_args().out.resolve())
