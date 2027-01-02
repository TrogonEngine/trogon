#!/usr/bin/env python3
"""Read the SDK catalog from a trusted local Trogon checkout using its MCP bridge."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys


def catalog(sdk, bridge, go, query, limit, offset):
    arguments = {"op": "features"}
    if query or limit is not None or offset:
        arguments.update(kind="sdk", query=query, offset=offset, limit=limit or 8)
    requests = [
        {"jsonrpc": "2.0", "id": 1, "method": "initialize",
         "params": {"protocolVersion": "2025-06-18", "capabilities": {},
                    "clientInfo": {"name": "trogon-sdk-search", "version": "1"}}},
        {"jsonrpc": "2.0", "method": "notifications/initialized"},
        {"jsonrpc": "2.0", "id": 2, "method": "tools/call",
         "params": {"name": "help", "arguments": arguments}},
    ]
    # The catalog belongs to this SDK, even when called from a game's workspace.
    result = subprocess.run(
        [go, "run", "-buildvcs=false", f"./{bridge}", "-sdk-only"],
        cwd=sdk, env=dict(os.environ, GOWORK="off", CGO_ENABLED="0"),
        input="".join(json.dumps(req) + "\n" for req in requests),
        stdout=subprocess.PIPE, text=True, check=True, timeout=180,
    )
    for line in result.stdout.splitlines():
        reply = json.loads(line)
        if "error" in reply:
            raise ValueError(reply["error"]["message"])
        if reply.get("id") == 2:
            response = reply["result"]
            body = response["content"][0]["text"]
            if response.get("isError"):
                raise ValueError(body)
            data = json.loads(body)
            if data.get("status") != "sdk_only":
                raise ValueError("Expected the standalone SDK catalog")
            return data
    raise ValueError("No feature response from the SDK bridge")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("query", nargs="?", default="", help="omit for all topic titles")
    parser.add_argument("--sdk", type=Path, default=Path.cwd(), help="Trogon module root")
    parser.add_argument("--go", help="Go executable or wrapper path")
    parser.add_argument("--limit", type=int, help="recipes per page (1 to 20)")
    parser.add_argument("--offset", type=int, default=0)
    args = parser.parse_args()
    sdk = args.sdk.resolve()
    # A game can select a pinned SDK with the original directory layout.
    bridge = "authoring/agents/cmd/mcp-bridge"
    if not (sdk / bridge / "main.go").is_file():
        bridge = "agents/cmd/mcp-bridge"
        if not (sdk / bridge / "main.go").is_file():
            parser.error("pass --sdk with the Trogon checkout containing the MCP bridge")
    if len(args.query) > 180 or args.offset < 0 or (
        args.limit is not None and not 1 <= args.limit <= 20
    ):
        parser.error("use up to 180 characters, a nonnegative offset and a limit of 1 to 20")
    # Linked engine worktrees live in <workspace>/fixes/<branch>.
    workspace = sdk.parent.parent if sdk.parent.name == "fixes" else sdk.parent
    fork = workspace / "forks/trogon-go/trogon/go"
    go = args.go or (str(fork) if fork.is_file() else "go")
    if os.sep in go:
        go = str(Path(go).resolve())
    try:
        data = catalog(sdk, bridge, go, args.query, args.limit, args.offset)
    except (OSError, subprocess.SubprocessError, ValueError, KeyError, IndexError, TypeError) as err:
        print(f"SDK lookup failed: {err}", file=sys.stderr)
        return 1
    print(json.dumps(data, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
