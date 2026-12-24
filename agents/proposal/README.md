# Scene proposals and playtest explanations

Sign in to a trusted CLI on the editor’s PATH. The adapters target Codex 0.177.1 (`codex login`) and Claude Code 2.1.317 (`claude auth login`). Availability checks only find the executable.

Each request starts a restricted CLI process in a temporary directory. Restrictions depend on CLI policy and do not isolate the filesystem. Requests can send data to a remote provider and use account credit. Keep secrets out. Requests time out after 90 seconds with no fallback.

- `Explain(ctx, evidence)` takes up to 16,384 characters of test evidence. Treat the 700-character response as untrusted text and rerun the case.
- `Brief(request)` shows the prompt, selected entity’s name and local transform, and any attached evidence. The prompt limit is 1,024 characters. The editor accepts 256 UTF-8 bytes.
- `Parse(data, request)` validates up to 16 KiB of JSON with one to three distinct alternatives. Each needs a title, rationale and changed fields. Use absolute local positions in metres, XYZ rotations in degrees and positive scale factors.

Review the changes, confirm the selection and revision, then apply through command history only with user approval.

## Test suggestions

- `SuggestBrief(request)` shows the design goal (1,024 characters) and the project's `Catalog`: registered actions and predicates, scene targets and step and tick limits.
- `Suggest(ctx, request)` on either adapter, or `ParseSuggestion(data, request)` for a pasted reply, validates one scenario of up to 16 KiB. It rejects unknown actions, predicates, targets and fields, null, missing or extra tick counts, runs over the limits and scenarios with no `expect`.
- A `Suggestion` is a preview. It cannot run, save or approve itself. `Preview()` lists the seed, total ticks, steps, checks and a digest. `Approve(Approval{Digest})` returns the scenario bytes only for the digest the user accepted. The caller runs or saves them.

Run `CGO_ENABLED=0 go test ./proposal` from the agents root. Tests use fake CLIs that replay recorded replies from `testdata/suggest`. They clear `PATH` and fail on any HTTP request, so CI makes no paid requests.
