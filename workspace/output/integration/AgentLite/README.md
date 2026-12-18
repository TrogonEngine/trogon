# Headless checks on Linux amd64

The [sample](profile.jsonl) records the headless host process only. Each row used a new Unix socket, two Go processors, a workspace world with seed 42, five batches of 120 ticks and a scene description after each batch. Each row reached hash `7abe8b78d394afa9` at tick 600. Memory readings from Linux procfs are in KiB. They exclude compilation, the MCP bridge, external jobs and the client.

| Executable and options | Measurement | Resident MiB |
| --- | --- | ---: |
| old, standard null host | Median of three after stepping | 17.7 |
| lite, no graphics | Median of three after stepping | 11.7 |
| visual, standard software renderer | After one 320×180 image | 106.6 |
| visual, one draw per second | After one 320×180 image | 36.7 |

The world is small. These figures describe the sample, with one run per visual configuration. There is no hardware GPU utilization measurement. The simulation-only test checks that the host has no renderer or device. The extraction test runs ten frames with no automatic render and then requests extraction explicitly.

Run these checks from the directory containing `integrated` and `plano-trogon`.

```sh
python3 -B plano-trogon/agent_check.py
cd integrated
CGO_ENABLED=0 go test -count=1 -short -tags agentapi ./agents/agentapi ./agents/cmd/mcp-bridge ./render/scenerender ./trogon/headless
CGO_ENABLED=1 go test -race -count=1 -tags agentapi ./agents/agentapi ./trogon/headless -run 'TestSharedCaptureInterval|TestViewportCapture|TestOnDemand|TestAgentLite'
```

The [test log](checks.log) includes the end-to-end MCP checks on an export of the pinned commits. The targeted Go tests ran on the equivalent local source.
