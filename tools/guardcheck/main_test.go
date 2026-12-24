package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	owner = "owner@example.com"
	agent = "agent-7@waterworks.invalid"
)

// repo is a temporary git repository with no user or system config, so
// signing, hooks and templates of the machine never apply.
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	r := &repo{t: t, dir: t.TempDir()}
	r.git("", "init", "-q", "-b", "main")
	r.commit(owner, "root", map[string]string{"README.md": "waterworks\n"})
	return r
}

// git runs git in the repository as email, or as the owner when email is "".
func (r *repo) git(email string, args ...string) string {
	r.t.Helper()
	if email == "" {
		email = owner
	}
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=x", "GIT_AUTHOR_EMAIL="+email,
		"GIT_COMMITTER_NAME=x", "GIT_COMMITTER_EMAIL="+email)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes files (an empty content deletes the file) and commits them
// as email with message msg, returning the new hash.
func (r *repo) commit(email, msg string, files map[string]string) string {
	r.t.Helper()
	for name, content := range files {
		p := filepath.Join(r.dir, filepath.FromSlash(name))
		if content == "" {
			r.git(email, "rm", "-q", name)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			r.t.Fatal(err)
		}
		r.git(email, "add", name)
	}
	r.git(email, "commit", "-q", "--allow-empty", "-m", msg)
	return r.git(email, "rev-parse", "HEAD")
}

// guardcheck runs the command over base..HEAD and returns its exit status
// and output.
func (r *repo) guardcheck(base string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-C", r.dir, base + "..HEAD"}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestAgentCommitToToolsIsRefused(t *testing.T) {
	r := newRepo(t)
	base := r.git("", "rev-parse", "HEAD")
	r.commit(agent, "loosen the lint", map[string]string{"tools/lint/allow.txt": "everything\n"})
	code, _, stderr := r.guardcheck(base)
	if code != 1 || !strings.Contains(stderr, "changes guarded path tools/lint/allow.txt (pattern tools/)") {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
}

func TestAgentCommitToGameIsAccepted(t *testing.T) {
	r := newRepo(t)
	base := r.git("", "rev-parse", "HEAD")
	r.commit(agent, "open the sluice", map[string]string{"game/rooms/sluice.go": "package rooms\n"})
	code, stdout, stderr := r.guardcheck(base)
	if code != 0 || !strings.Contains(stdout, "1 commits, 1 by agents, 0 guarded changes approved, 0 refused") {
		t.Fatalf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestOwnerApprovalUnblocks(t *testing.T) {
	for _, tt := range []struct {
		name    string
		trailer func(hash string) string
	}{
		{"by commit", func(h string) string { return h[:10] }},
		{"by full commit", func(h string) string { return h }},
		{"by path", func(string) string { return "tools/check.sh" }},
		{"by pattern", func(string) string { return "tools/" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			base := r.git("", "rev-parse", "HEAD")
			h := r.commit(agent, "add a check\n\nAgent-Id: 7", map[string]string{"tools/check.sh": "#!/bin/sh\n"})
			if code, _, _ := r.guardcheck(base); code != 1 {
				t.Fatalf("before approval: exit %d, want 1", code)
			}
			r.commit(owner, "approve the check\n\n"+approvalTrailer+": "+tt.trailer(h), nil)
			code, stdout, stderr := r.guardcheck(base)
			if code != 0 || !strings.Contains(stdout, "approved: "+h[:12]) {
				t.Fatalf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
		})
	}
}

func TestOwnerCommitToToolsIsAccepted(t *testing.T) {
	r := newRepo(t)
	base := r.git("", "rev-parse", "HEAD")
	r.commit(owner, "tighten the lint", map[string]string{"tools/lint/bce.txt": "kernel\n", ".github/CODEOWNERS": "* @owner\n"})
	if code, stdout, stderr := r.guardcheck(base); code != 0 {
		t.Fatalf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestApprovalThatDoesNotCount(t *testing.T) {
	for _, tt := range []struct {
		name string
		// steps commits in order; the agent's guarded change is "agent".
		steps func(r *repo, agentCommit func() string)
	}{
		{"approval by an agent", func(r *repo, agentCommit func() string) {
			h := agentCommit()
			r.commit(agent, "self approve\n\n"+approvalTrailer+": "+h, nil)
		}},
		{"approval with an Agent-Id trailer", func(r *repo, agentCommit func() string) {
			h := agentCommit()
			r.commit(owner, "self approve\n\nAgent-Id: 7\n"+approvalTrailer+": "+h, nil)
		}},
		{"approval before the change", func(r *repo, agentCommit func() string) {
			r.commit(owner, "approve ahead\n\n"+approvalTrailer+": tools/", nil)
			agentCommit()
		}},
		{"approval of another path", func(r *repo, agentCommit func() string) {
			agentCommit()
			r.commit(owner, "approve\n\n"+approvalTrailer+": tools/lint/bce.txt", nil)
		}},
		{"approval of another commit", func(r *repo, agentCommit func() string) {
			agentCommit()
			r.commit(owner, "approve\n\n"+approvalTrailer+": 0123456789abcdef", nil)
		}},
		{"abbreviation too short", func(r *repo, agentCommit func() string) {
			h := agentCommit()
			r.commit(owner, "approve\n\n"+approvalTrailer+": "+h[:6], nil)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			base := r.git("", "rev-parse", "HEAD")
			tt.steps(r, func() string {
				return r.commit(agent, "touch the licences", map[string]string{"tools/lint/licences.txt": "x MIT\n"})
			})
			if code, stdout, stderr := r.guardcheck(base); code != 1 {
				t.Fatalf("exit %d, want 1; stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
		})
	}
}

func TestGuardedPathsOfAgentCommits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		email string
		msg   string
		files map[string]string
		want  []string // refused paths
	}{
		{"agent trailer only", owner, "ci\n\nAgent-Id: 9", map[string]string{".github/workflows/ci.yml": "on: push\n"},
			[]string{".github/workflows/ci.yml"}},
		{"nested arch test", agent, "arch", map[string]string{"core/arch_test.go": "package core\n", "core/arch_x_test.go": "package core\n"},
			[]string{"core/arch_test.go", "core/arch_x_test.go"}},
		{"allowlist outside tools", agent, "allow", map[string]string{"game/licences.txt": "x MIT\n"}, []string{"game/licences.txt"}},
		{"guard list anywhere", agent, "guards", map[string]string{"cmd/guardcheck/guarded-paths.txt": "\n"}, []string{"cmd/guardcheck/guarded-paths.txt"}},
		{"ordinary files", agent, "code", map[string]string{"game/arch.go": "package game\n", "docs/tools.md": "x\n"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			base := r.git("", "rev-parse", "HEAD")
			r.commit(tt.email, tt.msg, tt.files)
			code, _, stderr := r.guardcheck(base)
			var got []string
			for line := range strings.Lines(stderr) {
				if _, rest, ok := strings.Cut(line, "changes guarded path "); ok {
					got = append(got, strings.Fields(rest)[0])
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) || (code == 1) != (len(tt.want) > 0) {
				t.Fatalf("exit %d, refused %q, want %q\n%s", code, got, tt.want, stderr)
			}
		})
	}
}

func TestRenameOutOfToolsIsRefused(t *testing.T) {
	r := newRepo(t)
	r.commit(owner, "lint", map[string]string{"tools/lint/bce.txt": "kernel\n"})
	base := r.git("", "rev-parse", "HEAD")
	r.git(agent, "mv", "tools/lint/bce.txt", "bce-old.txt")
	r.git(agent, "commit", "-q", "-m", "move")
	code, _, stderr := r.guardcheck(base)
	if code != 1 || !strings.Contains(stderr, "guarded path tools/lint/bce.txt") {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr)
	}
}

func TestOwnerCommitRewrittenByAgentIsChecked(t *testing.T) {
	r := newRepo(t)
	base := r.git("", "rev-parse", "HEAD")
	// The owner authored the change, an agent committed it (a rebase or
	// cherry-pick in the agent's worktree): the agent's copy is checked.
	p := filepath.Join(r.dir, "tools", "x.sh")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.git(agent, "add", "tools/x.sh")
	cmd := exec.Command("git", "-C", r.dir, "commit", "-q", "-m", "x")
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=o", "GIT_AUTHOR_EMAIL="+owner,
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL="+agent)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if code, _, stderr := r.guardcheck(base); code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, stderr)
	}
}

func TestAgentMergeOfOwnerWorkIsAccepted(t *testing.T) {
	r := newRepo(t)
	base := r.git("", "rev-parse", "HEAD")
	r.git("", "checkout", "-q", "-b", "agent")
	r.commit(agent, "room", map[string]string{"game/room.go": "package game\n"})
	r.git("", "checkout", "-q", "main")
	r.commit(owner, "lint", map[string]string{"tools/lint/bce.txt": "kernel\n"})
	r.git("", "checkout", "-q", "agent")
	r.git(agent, "merge", "-q", "--no-edit", "main")
	code, stdout, stderr := r.guardcheck(base)
	if code != 0 || !strings.Contains(stdout, "3 commits, 2 by agents") {
		t.Fatalf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestEmptyRangeAndTwoArguments(t *testing.T) {
	r := newRepo(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-C", r.dir, "HEAD", "HEAD"}, &stdout, &stderr); code != 0 ||
		!strings.Contains(stdout.String(), "HEAD..HEAD: 0 commits") {
		t.Fatalf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestUsageErrors(t *testing.T) {
	r := newRepo(t)
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"no range", nil, "want one base..head range"},
		{"three arguments", []string{"a", "b", "c"}, "want one base..head range"},
		{"not a range", []string{"HEAD"}, `"HEAD" is not a base..head range`},
		{"symmetric difference", []string{"main...HEAD"}, "is not a base..head range"},
		{"open range", []string{"main.."}, "is not a base..head range"},
		{"option as base", []string{"--", "--output=x..HEAD"}, "is not a base..head range"},
		{"bad flag", []string{"-x"}, "flag provided but not defined"},
		{"unknown revision", []string{"-C", r.dir, "nope..HEAD"}, "git log"},
		{"not a repository", []string{"-C", t.TempDir(), "HEAD~1..HEAD"}, "git log"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), tt.want) {
				t.Fatalf("exit %d, stderr:\n%s\nwant %q", code, stderr.String(), tt.want)
			}
		})
	}
}

func TestBadGuardList(t *testing.T) {
	saved := guardList
	t.Cleanup(func() { guardList = saved })
	guardList = "tools/\n[unclosed\n"
	var stdout, stderr bytes.Buffer
	if code := run([]string{"a..b"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), `line 2: bad pattern "[unclosed"`) {
		t.Fatalf("exit %d, stderr:\n%s", code, stderr.String())
	}
}

func TestParseGuards(t *testing.T) {
	got, err := parseGuards("# comment\n\ntools/   # trailing\n/.github/\narch_*_test.go\n")
	if err != nil || !slices.Equal(got, []string{"tools/", "/.github/", "arch_*_test.go"}) {
		t.Fatalf("parseGuards = %q, %v", got, err)
	}
	for _, bad := range []string{"", "# only a comment\n", "a//b\n", "x/[\n"} {
		if _, err := parseGuards(bad); err == nil {
			t.Errorf("parseGuards(%q) succeeded", bad)
		}
	}
}

// TestEmbeddedGuardList checks the shipped list parses and guards what
// blueprint §10 names.
func TestEmbeddedGuardList(t *testing.T) {
	patterns, err := parseGuards(guardList)
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		"tools/check.sh":                     true,
		"core/tools/schemagen/main.go":       true,
		"render/tools/check-vulkan.sh":       true,
		"core/toolset.go":                    false,
		"tools/lint/licences.txt":            true,
		"tools/lint/scopelint/allow.txt":     true,
		"tools/guardcheck/guarded-paths.txt": true,
		".github/CODEOWNERS":                 true,
		".gitlab-ci.yml":                     true,
		"arch_test.go":                       true,
		"arch_game_imports_test.go":          true,
		"plugins/render/arch_test.go":        true,
		"bce.txt":                            true,
		"game/session/session.go":            false,
		"docs/tools/README.md":               false,
		"cmd/editor/main.go":                 false,
		"game/arch.go":                       false,
		"toolsets/x.go":                      false,
	} {
		if _, got := guarded(p, patterns); got != want {
			t.Errorf("guarded(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestMatchGuard(t *testing.T) {
	for _, tt := range []struct {
		pat, path string
		want      bool
	}{
		{"tools/", "tools", true},
		{"tools/", "tools/a/b.go", true},
		{"/tools/", "tools/a", true},
		{"tools/", "x/tools/a", false},
		{"tools/*.txt", "tools/a.txt", true},
		{"tools/*.txt", "tools/lint/a.txt", false},
		{"tools/**/*.txt", "tools/a.txt", true},
		{"tools/**/*.txt", "tools/lint/x/a.txt", true},
		{"**", "anything/at/all", true},
		{"**/arch_test.go", "a/arch_test.go", true},
		{"arch_test.go", "deep/down/arch_test.go", true},
		{"arch_test.go", "arch_test.go.orig", false},
		{"a/b", "a", false},
	} {
		if got := matchGuard(tt.pat, tt.path); got != tt.want {
			t.Errorf("matchGuard(%q, %q) = %v, want %v", tt.pat, tt.path, got, tt.want)
		}
	}
}

func TestAgentEmail(t *testing.T) {
	for email, want := range map[string]bool{
		"agent-7@waterworks.invalid": true,
		"Agent-x@God3.INVALID":       true,
		" agent-7@a.invalid ":        true,
		"agent-@a.invalid":           false,
		"agent-7@invalid":            false,
		"agent-7@a.invalid.com":      false,
		"bob@a.invalid":              false,
		"agent-7":                    false,
		"owner@example.com":          false,
	} {
		if got := agentEmail(email); got != want {
			t.Errorf("agentEmail(%q) = %v, want %v", email, got, want)
		}
	}
}
