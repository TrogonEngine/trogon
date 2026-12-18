"""Test local SDK tool archives with a disposable Git revision and no publication."""
import argparse
import json
from pathlib import Path
import re
import shutil
import tempfile

import modules

IMAGE = "debian@sha256:7b140f374b289a7c2befc338f42ebe6441b7ea838a042bbd5acbfca6ec875818"


def fixture(root, stage, env):
    sdk = root/"sdk"
    shutil.copytree(stage/"modules/trogon", sdk)
    env.update(GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1",
               GIT_AUTHOR_NAME="Trogon integration agent", GIT_COMMITTER_NAME="Trogon integration agent",
               GIT_AUTHOR_EMAIL="agent-local@waterworks.invalid", GIT_COMMITTER_EMAIL="agent-local@waterworks.invalid",
               GIT_AUTHOR_DATE="2026-12-17T00:00:00Z", GIT_COMMITTER_DATE="2026-12-17T00:00:00Z")
    for args in (("init","-q","-b","integration"), ("add","-f","--","."),
                 ("commit","-qm","Local SDK archive test fixture\n\nAgent-Id: local")):
        modules.run(sdk, env, "git", *args)
    return sdk


def check(stage, out, container):
    modules.verify(stage)
    env, mirror = modules.toolchain()
    out.mkdir(parents=True, exist_ok=False)
    source = json.loads((stage/"source.json").read_text())
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        env = modules.isolated(env, root/"cache", stage/"proxy", mirror)
        env["GOFLAGS"] = "-modcacherw"
        sdk = fixture(root, stage, env)
        revision = modules.run(sdk, env, "git", "rev-parse", "HEAD").strip()
        result = dict(source=modules.digest(stage/"source.json"), fixture=revision,
                      sdk=source["modules"][modules.SDK]["version"])
        if container:
            # The offline trial must use the exact image already available here.
            env["TROGON_CONTAINER_ENGINE"] = "docker"
            modules.run(sdk, env, "docker", "image", "inspect", IMAGE)
            text = modules.run(sdk, env, "bash", "packaging/clean-machine.sh", IMAGE, log=out/"machine.log")
            for required in ("clean machine verification passed", "user     65534:65534",
                             "corrupted archive refused", "rollback to corrupted previous refused",
                             "rollback to previous", "rollback to current", "current stays",
                             "provenance ok: 3 tools, revision "+revision):
                modules.require(required in text, "missing proof: "+required)
            result.update(image=IMAGE,
                          archive=re.search(r"Identical archives from two builds: ([0-9a-f]{64})", text)[1],
                          bundle=re.search(r"Host bundles: previous ([0-9a-f]{64})", text)[1])
        else:
            text = modules.run(sdk, env, "bash", "packaging/test-sdk-tools.sh", log=out/"test.log")
            result.update(bundle=re.search(r"offline restore and tamper rejection: ([0-9a-f]{64})", text)[1])
        modules.require(not modules.run(sdk, env, "git", "status", "--porcelain"), "packaging changed source")
        modules.dump(out/"result.json", result)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--container", action="store_true")
    args = parser.parse_args()
    check(args.stage.resolve(), args.out.resolve(), args.container)
