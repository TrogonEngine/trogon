"""Launch Pine Crossing in Studio with two live Go plugins on Linux."""
import argparse
import os
from pathlib import Path
import subprocess
import sys
import tempfile

import integrate
import live


def prepare(root, tmp, env):
    source = root / "trogon/examples/expedition"
    binary, project, game = live.prepare(root, tmp, env, game_source=source / "game")
    for name in ("forest", "scout"):
        live.build_worker(tmp, env, game / "go.work", name, source / name)
    env["TROGON_EXPEDITION"] = str(tmp)
    return binary, project, game


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=integrate.ROOT / "integrated")
    args = parser.parse_args()
    if sys.platform != "linux":
        parser.error("The worker memory budgets require Linux")
    env = os.environ.copy()
    with tempfile.TemporaryDirectory(prefix="pine-crossing-") as folder:
        tmp = Path(folder)
        binary, project, game = prepare(args.root.resolve(), tmp, env)
        print("F5 to play. Click to route. Space pauses. N changes seed. R restarts stopped workers.")
        print("Edit these temporary files while playing. Closing Studio discards these copies.")
        print("Forest density (0 to 1000)", tmp / "forest/main.go")
        print("Marsh cost (try 1 or 12)", tmp / "scout/main.go", flush=True)
        return subprocess.call([binary, "-project", project, "-preview", game,
                                "-preview-memory", str(2048 << 20)], env=env)


if __name__ == "__main__":
    sys.exit(main())
