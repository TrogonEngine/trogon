# Trogon Agents

Review scene edits from Codex or Claude Code before applying them. Compare stale proposals against the latest scene and undo one author's changes at a time.

Try the review workflow from this checkout with Go 1.27 or later. The tests use local scenes and need no agent credentials.

```sh
CGO_ENABLED=0 go test ./review
```

[Connect an agent](GETTING_STARTED.md#connect-an-agent) · [Review proposals](https://trogonengine.github.io/docs/agents/review/) · [Agent API](https://trogonengine.github.io/docs/agents/agent-api/)
