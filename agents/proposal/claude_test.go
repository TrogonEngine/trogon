package proposal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fakeClaude() error {
	want := []string{"--print", "--output-format", "json", "--safe-mode", "--restricted", "--tools", "", "--strict-mcp-config", "--disable-slash-commands", "--no-chrome", "--no-session-persistence", "--permission-mode", "dontAsk", "--permission-prompts", "none"}
	if !slices.Equal(os.Args[1:], want) {
		return errors.New("missing CLI restrictions")
	}
	for _, key := range []string{"TROGON_SECRET", "OPENAI_API_KEY", "CODEX_HOME", "CODEX_THREAD_ID", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN"} {
		if os.Getenv(key) != "" {
			return errors.New("unexpected environment variable")
		}
	}
	if os.Getenv("CLAUDE_CODE_DISABLE_CLAUDE_MDS") != "1" || os.Getenv("CLAUDE_CONFIG_DIR") != "test-login" {
		return errors.New("wrong account context")
	}
	wd, err := os.Getwd()
	if err != nil || !strings.HasPrefix(filepath.Base(wd), "trogon-review-") {
		return errors.New("wrong directory")
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		return errors.New("directory not empty")
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	prompt := string(data)
	if strings.HasPrefix(prompt, suggestInstructions) {
		if want, _ := SuggestBrief(lampsRequest()); prompt != want {
			return errors.New("unexpected suggestion brief")
		}
		reply, err := fakeReply()
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(reply)
		return err
	}
	request := exampleRequest()
	request.Evidence = "gate open at tick 65"
	brief, _ := Brief(request)
	reply := examplePlan
	switch {
	case strings.Contains(prompt, "cli-failure"):
		return errors.New("sign in")
	case strings.Contains(prompt, "hang-cli"):
		time.Sleep(10 * time.Second)
	case strings.Contains(prompt, "error-envelope"):
		fmt.Print(`{"type":"result","subtype":"success","is_error":true,"result":"sensitive login issue"}`)
		return nil
	case strings.Contains(prompt, "wrong-type"):
		fmt.Print(`{"type":"system","subtype":"success","result":"sensitive system data"}`)
		return nil
	case strings.Contains(prompt, "oversized-envelope"):
		fmt.Print(strings.Repeat("x", maxClaudeEnvelope+1))
		return nil
	case strings.Contains(prompt, "oversized-result"):
		reply = strings.Repeat("x", MaxPlanBytes+1)
	case strings.Contains(prompt, "malformed-plan"):
		reply = `{"alternatives":[{"title":"Bad","rationale":"Run.","command":"illegal"}]}`
	case strings.Contains(prompt, "stepHeight=39") && strings.Contains(prompt, "hypothesis") && !strings.Contains(prompt, "Luz"):
		reply = "Observed 39 cm.\nCheck the side route."
	case prompt != brief:
		return errors.New("mismatched prompt")
	}
	b, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"session_id":"sensitive","result":%s}`, b)
	return nil
}

func TestClaudeCode(t *testing.T) {
	installFake(t, "claude")
	t.Setenv("CLAUDE_CONFIG_DIR", "test-login")
	for _, k := range []string{"CODEX_HOME", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN"} {
		t.Setenv(k, "secret-marker")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	c := ClaudeCode{}
	if !ClaudeAvailable() {
		t.Fatal("Claude fixture not found")
	}
	r := exampleRequest()
	r.Evidence = "gate open at tick 65"
	p, err := c.Propose(t.Context(), r)
	if err != nil || len(p.Alternatives) != 2 {
		t.Fatalf("propose = %+v %v", p, err)
	}
	text, err := c.Explain(t.Context(), "stepHeight=39")
	if err != nil || text != "Observed 39 cm. Check the side route." {
		t.Fatalf("explain = %q %v", text, err)
	}

	for _, s := range []string{"cli-failure", "error-envelope", "wrong-type", "oversized-result", "oversized-envelope"} {
		if text, err := c.Explain(t.Context(), s); err == nil || text != "" || strings.Contains(err.Error(), "sensitive") {
			t.Errorf("accepted %s: %q %v", s, text, err)
		}
	}
	r.Prompt = "malformed-plan"
	if _, err := c.Propose(t.Context(), r); err == nil {
		t.Error("accepted invalid plan")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if _, err := c.Explain(ctx, "hang-cli"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout = %v", err)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.Explain(stopped, "evidence"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel = %v", err)
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Errorf("temporary files remain: %v %v", files, err)
	}
}

func TestClaudeUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if ClaudeAvailable() {
		t.Fatal("found unexpected claude binary")
	}
	if _, err := (ClaudeCode{}).Explain(t.Context(), "text"); !errors.Is(err, ErrClaudeUnavailable) {
		t.Fatal(err)
	}
}
