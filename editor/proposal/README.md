# Model proposals and playtest explanations

The editor can ask Codex or Claude Code for a diagnosis or a small set of candidate edits. Each request starts a separate CLI process. The game and the editor keep ownership of the world.

## Configure the editor host

### Codex

Install a current Codex CLI on the editor's PATH and sign in with `codex login`. Check the account with `codex login status`. The adapter uses the flags from Codex CLI 0.177.1. Checking `CodexAvailable()` only checks for the executable. It makes no request.

The editor launches `codex exec` directly in an empty temporary directory, passes the prompt on stdin and reads only the final answer file. It requests an ephemeral read-only session with approvals set to never. User config is ignored while account authentication remains available to the CLI. It requests that shell tools, apps, plugins, hooks, browser use, multi-agent features, memory and web search be disabled. CLI policies and feature support depend on the installed version. A read-only session is not filesystem isolation. Use a trusted installation.

### Claude Code

Install Claude Code on the editor's PATH. Sign in with `claude auth login` and check the account with `claude auth status`. The adapter targets the [CLI flags](https://code.claude.com/docs/en/cli-reference) in Claude Code 2.1.317. `ClaudeAvailable()` only checks for the executable.

The adapter starts `claude --print` in an empty directory. It passes the prompt on stdin and reads the final result from [JSON output](https://code.claude.com/docs/en/headless). It selects restricted and safe modes, disables built-in tools, slash commands, browser integration and session persistence, and uses strict MCP configuration with no servers supplied. Permission prompts are denied. Managed policies still apply. The CLI owns authentication and can use an existing signed-in account, including a custom `CLAUDE_CONFIG_DIR`. The editor does not pass API keys or OAuth tokens through the environment.

### Privacy and limits

Submitting a request can send its contents to a remote model and consume account usage. Do not include sensitive data. The adapter omits project paths, scene files, session IDs and API keys from the prompt. It drops CLI logs, filters inherited environment variables and deletes its own scratch directory on return. Cancellation and the 90-second deadline stop the request. There is no fallback provider.

## Investigate a failure

Both providers implement `Explain(ctx, evidence)`, which accepts up to 16,384 characters of evidence. Supply measured results and the intended outcome. For example, include a failed route, its movement settings and a neighboring setting that passed. The model is asked to separate observations from hypotheses and give one next check. Display the reply as untrusted plain text, limited to 700 characters. Verify any diagnosis by running the relevant case again. Text from this path cannot enter the edit workflow directly.

## Review an edit

`Brief(request)` produces the exact instructions and input for a proposal. The data consists of a prompt of up to 1,024 characters and one entity's name and local transform. The editor limits the input field to 256 UTF-8 bytes and can attach one selected playtest record when explicitly requested. Evidence is limited to 16,384 characters. The entity identifier, revision and document remain with the caller. A different provider can implement `Provider` or use `Parse(data, request)` on a JSON response.

For a lamp at local position `[0,1,0]`, an example answer is

```json
{
  "alternatives": [
    {"title":"Raise lamp","rationale":"Move the lamp up by one metre.","position":[0,2,0]},
    {"title":"Offset lamp","rationale":"Move it half a metre to the right.","position":[0.5,1,0]}
  ]
}
```

A reply is one JSON object up to 16 KiB with one to three distinct alternatives. Each needs a title and rationale. Optional properties are `name`, `position`, `rotation` and `scale`. Each vector has three absolute components in the original entity's local space. Positions are in metres, rotations in XYZ degrees, and scale factors must be positive. Omit unchanged fields. Unknown or duplicate keys, nulls, unchanged alternatives and invalid or oversized values fail validation.

Review the actual field changes. Recheck the original selection and document revision before applying a chosen edit through the editor's command history. A model reply never grants permission to write.

## Offline checks

Run `CGO_ENABLED=0 go test ./editor/proposal` from the Trogon root. Tests put a private copy of the test executable on PATH as fake Codex and Claude Code CLIs. They check the argument list, prompt, directory, environment, cancellation, output limits and parsing. These offline checks exercise the local protocol. They do not verify a live account or contact a model.
