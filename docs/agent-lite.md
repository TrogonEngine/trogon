# A headless agent on a small budget

This SDK revision pins the matching Agents and Render modules. You can run it from a standalone checkout or the integrated Go workspace. The launcher needs Bash 5.1+, a Unix socket, a short temporary path and Go 1.27. It speaks MCP over standard input and output. Use it as an MCP server command. It waits for a client and opens no window.

Pass the absolute path of `tools/agent-lite.sh` inside the SDK checkout to Bash. Set `GOWORK=off` for a standalone checkout. A client configuration for one on-demand image per second can look like this.

```json
{
  "mcpServers": {
    "trogon": {
      "command": "bash",
      "args": ["/absolute/path/to/integrated/trogon/tools/agent-lite.sh", "1"]
    }
  }
}
```

| Argument | Available work |
| --- | --- |
| Omitted or 0 | Simulation, scene queries, bounding boxes and state hashes. No graphics device or renderer. |
| 1 to 5 | Also permit software captures up to this many new draws per second across all sessions. |

Start with `world.create` for `ws:play`, then `sim.step` for the desired ticks. Prefer `viewport.describe` to inspect positions. Use `viewport.capture` when pixels are needed. No image is drawn during ordinary ticks. A cached answer can return sooner than a new draw. A changed view may return `busy` with `retry_after_ms`. Request `settle: true` to wait for a settled image within the request timeout. Other clients can still advance the simulation between draws. Software rendering itself can take longer than the requested interval.

This host starts with an empty workspace and the SDK test meshes available. It creates a private socket and token for one run with read and simulation permissions, plus capture for visual mode. It grants no file access or document editing scope. Closing the client's standard input stops the bridge and host. First startup compiles the binaries and can take longer than later runs.

## Direct host options

For existing project integrations, build the usual `cmd/headless` with `-tags agentapi`, supply `-agent-socket` and `-token-file`, then add `-agent-lite` for no graphics or `-agent-fps 1` for thumbnails. Positive rates imply lite mode and default to software. An explicit hardware backend remains available for projects that need it. For a static simulation-only binary use `-tags agentapi,nullbackend`. Omitting the new flags preserves the normal host.

The lightweight host uses one asset loader, a 128 KiB log ring with up to 128 records, two snapshots per world and one job per session. Visual mode limits images to 320×180, shades at half resolution per axis, uses a single frame in flight and reduces shadow and probe dimensions. The default 64 MiB renderer budget guides texture allocation. The launcher defaults to two Go processors and a 96 MiB soft Go memory target per process. Override with `GOMAXPROCS` and `GOMEMLIMIT`. These settings do not cap total resident memory. The compiler, client, project jobs and external processes use separate resources.
