"""Prepare SHA256SUMS, or sign and verify it offline with OpenSSL."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

LIST = "SHA256SUMS"
SIGNATURE = LIST + ".sig"
KEY_ENV = "TROGON_SIGNING_KEY"


def checksums(root, names):
    if not names or len(set(n.casefold() for n in names)) != len(names):
        raise ValueError("expected distinct release files")
    lines = []
    for name in sorted(names):
        if (not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.+_~-]*", name)
                or name.casefold() in {LIST.casefold(), SIGNATURE.casefold()}):
            raise ValueError("invalid release file name")
        path = root / name
        if path.is_symlink() or not path.is_file():
            raise ValueError("expected a regular release file")
        with path.open("rb") as f:
            digest = hashlib.file_digest(f, "sha256").hexdigest()
        lines.append(f"{digest}  {name}\n")
    return "".join(lines).encode("ascii")


def publish(path, data):
    with tempfile.TemporaryDirectory(dir=path.parent) as tmp:
        ready = Path(tmp) / "ready"
        ready.write_bytes(data)
        os.link(ready, path)


def validate(root):
    path = root / LIST
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 4 << 20:
        raise ValueError("expected a regular checksum list")
    data = path.read_bytes()
    names = [line[66:] for line in data.decode("ascii").splitlines()]
    if data != checksums(root, names):
        raise ValueError("release contents or checksum list changed")
    return data


def key_ready():
    value = os.getenv(KEY_ENV)
    return bool(value and Path(value).is_file() and os.access(value, os.R_OK))


def status(root):
    data = validate(root)
    return {"files": len(data.splitlines()), "list_sha256": hashlib.sha256(data).hexdigest(),
            "openssl": bool(shutil.which("openssl")), "signing_key_available": key_ready(),
            "signature_present": (root / SIGNATURE).is_file()}


def check_signature(data, signature, public_key):
    result = subprocess.run(["openssl", "dgst", "-sha256", "-verify", public_key.resolve(),
                             "-signature", signature.resolve()], input=data,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if result.returncode:
        raise ValueError("signature verification failed")


def sign(root, public_key):
    data = validate(root)
    if not key_ready():
        raise ValueError(f"configure {KEY_ENV} with a readable PEM file")
    key = Path(os.environ[KEY_ENV]).resolve()
    if key.is_relative_to(root.resolve()):
        raise ValueError("keep signing keys outside the release directory")
    result = subprocess.run(["openssl", "dgst", "-sha256", "-sign", key, "-passin", "pass:"],
                            input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if result.returncode:
        raise ValueError("OpenSSL could not sign with the configured key")
    with tempfile.TemporaryDirectory() as tmp:
        signature = Path(tmp) / "candidate"
        signature.write_bytes(result.stdout)
        check_signature(data, signature, public_key)
    publish(root / SIGNATURE, result.stdout)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for verb in ("prepare", "status", "sign", "verify"):
        cmd = commands.add_parser(verb)
        cmd.add_argument("root", type=Path)
        if verb == "prepare":
            cmd.add_argument("names", nargs="+")
        if verb in ("sign", "verify"):
            cmd.add_argument("--public-key", required=True, type=Path)
    args = parser.parse_args()
    if args.command == "prepare":
        publish(args.root / LIST, checksums(args.root, args.names))
    elif args.command == "sign":
        sign(args.root, args.public_key)
    elif args.command == "verify":
        check_signature(validate(args.root), args.root / SIGNATURE, args.public_key)
    print(json.dumps(status(args.root), sort_keys=True))
