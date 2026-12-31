# Trogon Agents

Review scene edits from Codex or Claude Code before applying them. Compare stale proposals against the latest scene and undo one author's changes at a time.

Try the review workflow from this checkout with Go 1.27 or later. The tests use local scenes and need no agent credentials.

```sh
CGO_ENABLED=0 go test ./review
```

[Connect an agent](GETTING_STARTED.md#connect-an-agent) · [Review proposals](https://trogonengine.github.io/docs/agents/review/) · [Agent API](https://trogonengine.github.io/docs/agents/agent-api/)

## Agent skills

The [skills](skills) directory contains one folder per skill. For Codex, copy the folders you want into `$CODEX_HOME/skills` (default `~/.codex/skills`). Open a new session in the game or SDK checkout.

Start with [`$trogon-engine`](skills/trogon-engine/SKILL.md) to create a game, search the local SDK or choose a specialized skill. For example, ask “Use $trogon-engine to create a game named Waypoint and verify the first route without opening a window.”

Use [`$trogon-agents`](skills/trogon-agents/SKILL.md) to inspect a saved Studio level or play a running game through MCP. The skill includes a terminal client for temporary sessions.
