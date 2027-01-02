"""Local MCP integration test. No provider account, API traffic or user settings."""

import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

out = pathlib.Path(sys.argv[1]).resolve()
bridge = str(out / "mcp-bridge")


def setup(name):
    return [bridge, "-attach", "auto", "-client", name]


def permissions(root, env):
    for name in ("player", "claude"):
        with subprocess.Popen(
            setup(name),
            cwd=root,
            env=env,
            text=True,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
        ) as server:

            def play(op, **args):
                print(
                    json.dumps(
                        dict(
                            jsonrpc="2.0",
                            id=1,
                            method="tools/call",
                            params=dict(name="play", arguments=dict(op=op, **args)),
                        )
                    ),
                    file=server.stdin,
                    flush=True,
                )
                return json.loads(server.stdout.readline())["result"]

            data = play("look")
            obj = json.loads(data["content"][-1]["text"])["state"]["objects"][0]
            assert not play("history").get("isError")
            if name == "player":
                assert play("do", steps=[dict(hold=["forward"], ticks=2)]).get(
                    "isError"
                )
                assert play("mark").get("isError")
                assert play("scenario", scenario={"steps":[{"action":"idle","ticks":1}]}).get("isError")
            assert play("edit", object=obj["id"], position=[1, 2, 3]).get("isError")
            print(name, "read and denied operations OK")


def codex(root, env):
    home = root / "codex"
    home.mkdir()
    env = dict(env, CODEX_HOME=str(home))
    (home / "config.toml").write_text(
        f'[mcp_servers.trogon]\ncommand = "{bridge}"\nargs = {json.dumps(setup("codex")[1:])}\n[mcp_servers.trogon.env]\nXDG_CACHE_HOME = "{root}"\n'
    )
    server = subprocess.Popen(
        ["codex", "app-server"],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=open(root / "cx.log", "w"),
        cwd=root,
        env=env,
        text=True,
    )

    def rpc(method, params):
        print(
            json.dumps(dict(id=1, method=method, params=params, jsonrpc="2.0")),
            file=server.stdin,
            flush=True,
        )
        while True:
            line = server.stdout.readline()
            if not line:
                raise Exception("Codex app server exited")
            v = json.loads(line)
            if v.get("id") != 1:
                continue
            if "error" in v:
                raise Exception(str(v["error"])[:260])
            return v["result"]

    try:
        rpc(
            "initialize",
            dict(
                clientInfo={"name": "local_game_test", "version": "1.0"},
                capabilities={"experimentalApi": True},
            ),
        )
        print(
            json.dumps(dict(method="initialized", jsonrpc="2.0")),
            file=server.stdin,
            flush=True,
        )
        tid = rpc(
            "thread/start",
            dict(
                cwd=str(root),
                ephemeral=True,
                approvalPolicy="never",
                sandbox="read-only",
            ),
        )["thread"]["id"]

        def play(op, **kw):
            v = rpc(
                "mcpServer/tool/call",
                dict(
                    threadId=tid,
                    server="trogon",
                    tool="play",
                    arguments=dict(op=op, **kw),
                ),
            )
            if v.get("isError"):
                raise Exception(str(v)[:260])
            return json.loads(v["content"][-1]["text"])

        ls = play("runtimes")
        assert len(ls) == 1, (ls, list((root / "Trogon" / "runtimes").glob("*")))
        play("select", runtime_id=ls[0]["id"])
        play("look")
        m = play("mark")
        p = m["state"]["position"]
        print("Codex connected, mark", m["mark"], p)
        moved = play("do", steps=[{"hold": ["forward"], "ticks": 10}])
        assert moved["state"]["position"] != p
        h = play("history")
        assert "codex" in h["clients"] and any(
            e["method"] == "play.do" for e in h["entries"]
        )
        play("back", mark=m["mark"])
        o = m["state"]["objects"][0]
        play("edit", object=o["id"], position=[1, 2, 3])
        play("back", mark=m["mark"])
        first = play("visual", record=True, baseline="room")
        check = play("visual", baseline="room")
        print("Codex visual", first, check)
        assert first["recorded"] and not check["review"]
        plan = dict(
            steps=[dict(action="idle", ticks=3, expect="same")],
            checks={"same": dict(at="/scene", op="eq", value=m["state"]["scene"])},
            budget=dict(frame_ms=10000, heap_bytes=2**32),
            repeat=2,
        )
        for record in (True, False):
            run = play("scenario", scenario=plan, pictures={"1": "start", "2": "end"}, record=record)
            assert run["failures"] == 0 and run["ticks"] == 6, run
            assert run["cost"]["max_frame_ms"] > 0 and run["cost"]["peak_heap_bytes"] > 0, run
            assert not play("look")["state"]["controlled"]
        too_large = play("scenario", scenario=dict(
            steps=[dict(action="idle", ticks=301)], budget=dict(heap_bytes=1)))
        assert too_large["failures"] == 1 and too_large["ticks"] == 300, too_large
        assert "heap" in too_large["observations"][0]["reason"], too_large
        assert not play("look")["state"]["controlled"]
        retry = play("scenario", scenario=plan)
        assert retry["failures"] == 0 and retry["ticks"] == 6, retry
        print("Scoped live budgets stopped at 300 ticks and passed a fresh run", retry["cost"])
        failed = play("scenario", scenario=dict(steps=[
            dict(action="idle", ticks=301, expect="moved"),
            dict(action="right", ticks=10),
        ]))
        assert failed["failures"] == 1 and failed["ticks"] == 301, failed
        assert not play("look")["state"]["controlled"]
        play("do", steps=[dict(hold=["forward"], ticks=10)])
        saved = play("mark")
        assert saved["state"]["position"] != p and (root / "walk.mark").is_file()
        play("release")
        print("Codex real app-server MCP OK including visual checkpoints, failure and release")
        return saved
    finally:
        server.stdin.close()
        try:
            server.wait(5)
        except subprocess.TimeoutExpired:
            server.terminate()
            server.wait()


def claude(root, env):
    # Only the model responses are fixtures. Claude Code performs discovery,
    # schema validation and all tool calls through its real stdio transport.
    calls = [
        dict(op="look"),
        dict(op="do", steps=[dict(hold=["right"], ticks=7)]),
        dict(op="history"),
        dict(op="scenario", scenario=dict(
            steps=[dict(action="left", ticks=10, expect="moved")], repeat=2)),
        dict(op="release"),
    ]
    returned = []

    class Model(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            body = json.loads(self.rfile.read(int(self.headers["content-length"])))
            tools = [m["name"] for m in body.get("tools", [])]
            name = next((n for n in tools if n.endswith("__play")), None)
            if name is None:
                print("Claude has no play tool", tools[:5])
                self.send_error(400)
                return
            results = [
                c
                for m in body["messages"]
                if isinstance(m["content"], list)
                for c in m["content"]
                if c["type"] == "tool_result"
            ]
            if len(results) > len(returned):
                returned.append(results[-1])
                print(
                    "Claude Code returned",
                    len(returned),
                    "error",
                    results[-1].get("is_error", False),
                )
            i = len(returned)
            use = i < len(calls)
            msg = dict(
                id="msg_test" + str(i),
                type="message",
                role="assistant",
                model=body["model"],
                content=[],
                stop_reason=None,
                stop_sequence=None,
                usage={"input_tokens": 2, "output_tokens": 1},
            )
            block = (
                dict(type="tool_use", id="toolu_" + str(i), name=name, input={})
                if use
                else dict(type="text", text="")
            )
            delta = (
                dict(type="input_json_delta", partial_json=json.dumps(calls[i]))
                if use
                else dict(type="text_delta", text="Done")
            )
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def send(kind, **data):
                self.wfile.write(
                    (
                        "event: "
                        + kind
                        + "\ndata: "
                        + json.dumps(dict(type=kind, **data))
                        + "\n\n"
                    ).encode()
                )
                self.wfile.flush()

            send("message_start", message=msg)
            send("content_block_start", index=0, content_block=block)
            send("content_block_delta", index=0, delta=delta)
            send("content_block_stop", index=0)
            send(
                "message_delta",
                delta={
                    "stop_reason": "tool_use" if use else "end_turn",
                    "stop_sequence": None,
                },
                usage={"output_tokens": 2},
            )
            send("message_stop")

    model = ThreadingHTTPServer(("127.0.0.1", 0), Model)
    threading.Thread(target=model.serve_forever, daemon=True).start()
    cfg = json.dumps(
        {
            "mcpServers": {
                "trogon": {
                    "command": bridge,
                    "args": setup("claude")[1:],
                    "env": {"XDG_CACHE_HOME": str(root)},
                }
            }
        }
    )
    env = dict(
        env,
        ANTHROPIC_BASE_URL=f"http://127.0.0.1:{model.server_port}",
        ANTHROPIC_API_KEY="local-test-only",
        CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1",
        CLAUDE_CONFIG_DIR=str(root / "claude"),
        DISABLE_AUTOUPDATER="1",
    )
    try:
        proc = subprocess.run(
            [
                "claude",
                "--bare",
                "--strict-mcp-config",
                "--no-session-persistence",
                "--mcp-config",
                cfg,
                "--allowedTools",
                "mcp__trogon__play",
                "--tools",
                "",
                "-p",
                "Run the local game fixture, then release.",
            ],
            cwd=root,
            env=env,
            capture_output=True,
            text=True,
            timeout=45,
        )
        if proc.returncode or len(returned) != len(calls):
            print("Claude", proc.returncode, proc.stderr[:220], proc.stdout[:280])
        assert (
            proc.returncode == 0
            and len(returned) == len(calls)
            and all(not r.get("is_error") for r in returned)
        )
        assert (
            "claude" in str(returned[2])
            and "play.do" in str(returned[2])
            and "position" in str(returned[0])
            and '"failures":0' in str(returned[3])
        )
        print("Claude Code real MCP OK")
    finally:
        model.shutdown()


@contextmanager
def running_game(root, env, resume=False):
    connection = root / ("resumed" if resume else "connection")
    game = subprocess.Popen(
        [
            str(out / ("first-person-live" if (out / "first-person-live").exists() else "game")),
            "-project",
            str(root / "demo"),
            "-agent",
            str(connection),
            "-checkpoint-in" if resume else "-checkpoint-out",
            str(root / "walk.mark"),
            "-agent-codex",
            "edit",
            "-agent-player",
            "read",
        ],
        stdout=subprocess.DEVNULL,
        stderr=open(root / "game.log", "w"),
        env=env,
        cwd=root,
    )
    try:
        for i in range(100):
            if (connection / "agent.sock").is_socket():
                break
            if game.poll() is not None:
                raise Exception((root / "game.log").read_text()[-300:])
            time.sleep(0.1)
        else:
            raise TimeoutError("game did not publish a socket")
        time.sleep(0.35)
        yield connection
    finally:
        if game.poll() is None:
            game.terminate()
            try:
                game.wait(4)
            except subprocess.TimeoutExpired:
                game.kill()
                game.wait()


with tempfile.TemporaryDirectory(prefix="mcpgame-") as d:
    root = pathlib.Path(d)
    env = {
        k: os.environ[k]
        for k in ["PATH", "DISPLAY", "XAUTHORITY", "LANG", "XDG_RUNTIME_DIR", "VK_DRIVER_FILES", "GOD3_GFX_BACKEND"]
        if k in os.environ
    }
    env.update(HOME=d, XDG_CACHE_HOME=d, XDG_CONFIG_HOME=d, TMPDIR=d)
    shutil.copytree(out / ("FirstPerson" if (out / "FirstPerson").exists() else "demo"), root / "demo")
    with running_game(root, env):
        permissions(root, env)
        saved = codex(root, env)
        claude(root, env)
    with running_game(root, env, resume=True) as connection:
        request = dict(jsonrpc="2.0", id=1, method="tools/call",
                       params=dict(name="play", arguments=dict(op="look")))
        result = subprocess.run(
            [bridge, "-attach", str(connection), "-client", "player"],
            cwd=root, env=env, input=json.dumps(request) + "\n", text=True,
            capture_output=True, timeout=30, check=True,
        )
        look = json.loads(json.loads(result.stdout)["result"]["content"][-1]["text"])
        assert look["state"]["position"] == saved["state"]["position"], look
        assert look["tick"] >= saved["tick"], look
        print("Standalone checkpoint restored in a new process", look["state"]["position"])
