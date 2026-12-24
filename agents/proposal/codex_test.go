package proposal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The child process is a private copy of the test binary. No installed
// model, account or network is needed, including on Windows.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "claude", "claude.exe":
		if err := fakeClaude(); err != nil {
			fmt.Fprintln(os.Stderr, "sensitive-cli-error:", err)
			os.Exit(1)
		}
		os.Exit(0)
	case "codex", "codex.exe":
		if err := fakeCLI(); err != nil {
			fmt.Fprintln(os.Stderr, "sensitive-cli-error:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	// No test may reach a provider. Hide any installed codex or claude and
	// fail on any HTTP request. Tests install fake CLIs per test.
	os.Setenv("PATH", "")
	http.DefaultTransport = noNetwork{}
	os.Exit(m.Run())
}

type noNetwork struct{}

func (noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	panic("test attempted a network request to " + r.URL.Host)
}

// fakeReply is the recorded reply the test placed beside the fake CLI.
func fakeReply() ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(filepath.Dir(exe), "reply"))
}

func fakeCLI() error {
	args := os.Args[1:]
	required := []string{"--ask-for-approval never exec", "--ignore-user-config", "--ephemeral", "--skip-git-repo-check", "--sandbox read-only", "--disable shell_tool", "--disable unified_exec", "--disable apps", "--disable hooks", "--disable plugins", "--disable browser_use", "--disable multi_agent", "web_search=\"disabled\""}
	for _, arg := range required {
		if !strings.Contains(strings.Join(args, " "), arg) {
			return errors.New("missing restriction")
		}
	}
	if args[len(args)-1] != "-" || os.Getenv("TROGON_SECRET") != "" || os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("CODEX_THREAD_ID") != "" {
		return errors.New("unexpected input or environment")
	}
	wd, err := os.Getwd()
	if err != nil || !strings.HasPrefix(filepath.Base(wd), "trogon-review-") {
		return errors.New("wrong directory")
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		return errors.New("working directory is not empty")
	}
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	in := string(b)
	if strings.HasPrefix(in, suggestInstructions) {
		if want, _ := SuggestBrief(lampsRequest()); in != want {
			return errors.New("unexpected suggestion brief")
		}
		reply, err := fakeReply()
		if err != nil {
			return err
		}
		i := slices.Index(args, "--output-last-message")
		return os.WriteFile(args[i+1], reply, 0600)
	}
	reply := examplePlan
	brief, _ := Brief(exampleRequest())
	switch {
	case strings.Contains(in, "fail-cli"):
		return errors.New("login failed")
	case strings.Contains(in, "oversized-answer"):
		reply = strings.Repeat("z", MaxPlanBytes+1)
	case strings.Contains(in, "oversized-diagnosis"):
		reply = strings.Repeat("ç", MaxDiagnosis+1)
	case strings.Contains(in, "hang-cli"):
		time.Sleep(10 * time.Second)
	case strings.Contains(in, "stepHeight=39") && strings.Contains(in, "hypothesis") && !strings.Contains(in, "Luz"):
		reply = "Observed 39 cm.\nHypothesis: the edge helps. Check a straight approach."
	case strings.Contains(in, "invalid-answer"):
		reply = `{"commands":["run"]}`
	case in != brief:
		return errors.New("unexpected prompt")
	}
	fmt.Print("progress, not JSON")
	i := slices.Index(args, "--output-last-message")
	if i < 0 || i+1 >= len(args) || !filepath.IsLocal(args[i+1]) {
		return errors.New("bad output path")
	}
	return os.WriteFile(args[i+1], []byte(reply), 0600)
}

func installFake(t *testing.T, name string) string {
	t.Helper()
	bin := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), b, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, k := range []string{"TROGON_SECRET", "OPENAI_API_KEY", "CODEX_THREAD_ID"} {
		t.Setenv(k, "secret-marker")
	}
	return bin
}

func TestCodex(t *testing.T) {
	installFake(t, "codex")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	c := Codex{}
	if !CodexAvailable() {
		t.Fatal("missing fixture")
	}
	p, err := c.Propose(t.Context(), exampleRequest())
	if err != nil || len(p.Alternatives) != 2 {
		t.Fatalf("plan = %+v %v", p, err)
	}
	text, err := c.Explain(t.Context(), "stepHeight=39")
	if err != nil || text != "Observed 39 cm. Hypothesis: the edge helps. Check a straight approach." {
		t.Fatalf("explain = %q %v", text, err)
	}
	for _, s := range []string{"", strings.Repeat("a", MaxEvidence+1), "oversized-diagnosis", "oversized-answer", "fail-cli"} {
		_, err := c.Explain(t.Context(), s)
		if err == nil || strings.Contains(err.Error(), "sensitive-cli-error") {
			t.Errorf("unexpected error %v", err)
		}
	}
	for _, s := range []string{"invalid-answer", "oversized-answer", "fail-cli"} {
		r := exampleRequest()
		r.Prompt = s
		if _, err := c.Propose(t.Context(), r); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if _, err := c.Explain(ctx, "hang-cli"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout = %v", err)
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.Propose(cancelled, exampleRequest()); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel = %v", err)
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Errorf("temporary files remain: %v %v", files, err)
	}
}

func TestCodexUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if CodexAvailable() {
		t.Fatal("reported available with an empty PATH")
	}
	if _, err := (Codex{}).Propose(t.Context(), exampleRequest()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
