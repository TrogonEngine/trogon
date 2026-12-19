"""Export the pinned module sources to a fresh, verified local workspace."""
import concurrent.futures
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent


def export(module, temp, workspace):
    repo = module["repository"]
    rev = module["commit"]
    target = workspace / module["path"]
    target.mkdir(parents=True)
    print(f"Fetching {repo} {rev[:12]}", flush=True)
    with tempfile.TemporaryDirectory(dir=temp) as folder:
        # Repository and index overrides survive a change of working directory.
        local = subprocess.check_output(["git", "rev-parse", "--local-env-vars"],
                                        cwd=folder, text=True).splitlines()
        env = {k: v for k, v in os.environ.items() if k not in local}
        env["GIT_INDEX_FILE"] = str(Path(folder).resolve() / ".git" / "index")

        def git(*args, data=None):
            return subprocess.check_output(["git", *args], cwd=folder, input=data, env=env)

        git("init", "--quiet")
        git("fetch", "--quiet", "--depth=1", "--no-tags",
            f"https://github.com/TrogonEngine/{repo}.git", rev)
        if git("rev-parse", "FETCH_HEAD").decode().strip() != rev:
            raise ValueError(f"unexpected revision for {repo}")
        git("read-tree", rev)
        # Match Go module archives, which omit nested modules.
        paths = set(git("ls-files", "-z").split(b"\0"))
        paths.discard(b"")
        paths.difference_update(name.encode() for name in module["exclude"])
        git("-c", "core.autocrlf=false", "checkout-index", "--prefix="+target.as_posix()+"/",
            "-z", "--stdin", data=b"\0".join(sorted(paths))+b"\0")
        for name, mode in module["modes"].items():
            (target / name).chmod(mode)


def verify(folder):
    for tool in ("integrate", "waterworks"):
        subprocess.run([sys.executable, "-B", ROOT/"plano-trogon"/(tool+".py"), folder, "--verify"],
                       check=True)


def main():
    # Check the packaged files even when reusing an existing export.
    sys.path.insert(0, str(ROOT / "plano-trogon"))
    import validate
    validate.verify_gpu_references(ROOT)
    dest = ROOT / "integrated"
    if dest.exists():
        verify(dest)
        return
    modules = json.loads((ROOT/"modules.json").read_text())
    with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
        candidate = Path(tmp) / "integrated"
        shutil.copytree(ROOT/"template", candidate)
        with concurrent.futures.ThreadPoolExecutor(max_workers=3) as pool:
            list(pool.map(lambda m: export(m, tmp, candidate), modules))
        verify(candidate)
        candidate.rename(dest)


if __name__ == "__main__":
    main()
