package proposal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ClaudeCode uses the signed-in Claude Code CLI with tools disabled.
type ClaudeCode struct{}

var ErrClaudeUnavailable = errors.New("Claude Code unavailable. Install claude and sign in")

// ClaudeAvailable only checks PATH. It never contacts a provider.
func ClaudeAvailable() bool {
	_, err := exec.LookPath("claude")
	return err == nil
}

func (ClaudeCode) Propose(ctx context.Context, r Request) (Plan, error) {
	return propose(ctx, r, runClaude)
}

func (ClaudeCode) Explain(ctx context.Context, evidence string) (string, error) {
	return explain(ctx, evidence, runClaude)
}

// The CLI includes per-request metadata around the answer. Bound the
// whole envelope as it arrives and separately check the extracted text.
const maxClaudeEnvelope = 128 << 10

type claudeOutput []byte

func (out *claudeOutput) Write(p []byte) (int, error) {
	if len(p) > maxClaudeEnvelope-len(*out) {
		return 0, errors.New("Claude Code response too large")
	}
	*out = append(*out, p...)
	return len(p), nil
}

func runClaude(parent context.Context, prompt string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := exec.LookPath("claude")
	if err != nil {
		return nil, ErrClaudeUnavailable
	}
	dir, err := os.MkdirTemp("", "trogon-review-")
	if err != nil {
		return nil, errors.New("could not create Claude Code scratch directory")
	}
	defer os.RemoveAll(dir)

	// --bare would turn off account auth. Safe mode keeps login while
	// disabling customizations. Restrict built-ins and MCP separately.
	cmd := exec.CommandContext(ctx, path, "--print", "--output-format", "json",
		"--safe-mode", "--restricted", "--tools", "", "--strict-mcp-config",
		"--disable-slash-commands", "--no-chrome", "--no-session-persistence",
		"--permission-mode", "dontAsk", "--permission-prompts", "none")
	cmd.Dir = dir
	cmd.Env = append(cliEnv("CLAUDE_CONFIG_DIR"), "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1")
	cmd.Stdin = strings.NewReader(prompt)
	var out claudeOutput
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("Claude Code failed. Check CLI version and sign-in with claude auth status")
	}
	return claudeResult(out)
}

// claudeResult extracts the final answer from the CLI's JSON envelope.
// Keep error messages, costs and account metadata out of the editor.
func claudeResult(out []byte) ([]byte, error) {
	var msg struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if json.Unmarshal(out, &msg) != nil || msg.Type != "result" || msg.Subtype != "success" ||
		msg.IsError || len(msg.Result) == 0 || len(msg.Result) > MaxPlanBytes {
		return nil, errors.New("Claude Code returned no valid final answer")
	}
	return []byte(msg.Result), nil
}
