#!/usr/bin/env python3
"""Drive a local Trogon stdio server one tool call per line, without client registration."""

import argparse
import base64
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def send(proc, method, params, number=None):
    message = {"jsonrpc": "2.0", "method": method, "params": params}
    if number is not None:
        message["id"] = number
    print(json.dumps(message), file=proc.stdin, flush=True)
    if number is None:
        return
    for line in proc.stdout:
        reply = json.loads(line)
        if reply.get("id") != number:
            continue  # Catalog change notifications can precede the next response.
        if "error" in reply:
            raise ValueError(reply["error"]["message"])
        return reply["result"]
    raise RuntimeError("Server disconnected. Check state before repeating any action.")


def show(result, pictures):
    for item in result.get("content", []):
        if item["type"] == "text":
            print(item["text"], flush=True)
        elif item["type"] == "image" and item["mimeType"] == "image/png":
            if pictures is None:
                print("PNG omitted. Supply --pictures DIR to keep captures.", file=sys.stderr)
                continue
            with tempfile.NamedTemporaryFile(dir=pictures, suffix=".png", delete=False) as png:
                png.write(base64.b64decode(item["data"], validate=True))
                print(json.dumps({"png": png.name}), flush=True)
    if result.get("isError"):
        raise RuntimeError("Tool reported an error. Stopping queued calls.")


def session(proc, pictures):
    send(proc, "initialize", {
        "protocolVersion": "2025-06-18",
        "capabilities": {},
        "clientInfo": {"name": "trogon-skill", "version": "1"},
    }, 1)
    send(proc, "notifications/initialized", {})
    tools = send(proc, "tools/list", {}, 2)["tools"]
    print(json.dumps({"tools": [tool["name"] for tool in tools]}), flush=True)
    for number, line in enumerate(sys.stdin, 3):
        line = line.strip()
        if not line:
            continue
        if line == "quit":
            break
        if line == "list" or line.startswith("schema "):
            tools = send(proc, "tools/list", {}, number)["tools"]
            if line == "list":
                print(json.dumps([tool["name"] for tool in tools]), flush=True)
            else:
                print(json.dumps([t for t in tools if t["name"] == line[7:].strip()]), flush=True)
            continue
        call = json.loads(line)
        if not isinstance(call, dict) or call.get("name") not in [t["name"] for t in tools]:
            raise ValueError("Choose a listed tool and provide its name and arguments")
        show(send(proc, "tools/call", call, number), pictures)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pictures", type=Path, help="existing folder for PNG captures")
    parser.add_argument("server", nargs=argparse.REMAINDER, help="trusted server executable and flags")
    args = parser.parse_args()
    if not args.server or (args.pictures and not args.pictures.is_dir()):
        parser.error("supply a server command and an existing directory if saving pictures")
    try:
        with subprocess.Popen(args.server, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              text=True, encoding="utf-8") as proc:
            try:
                session(proc, args.pictures)
            finally:
                proc.stdin.close()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
            return proc.returncode
    except (OSError, ValueError, RuntimeError, KeyError, TypeError) as err:
        print(f"Trogon session failed: {err}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
