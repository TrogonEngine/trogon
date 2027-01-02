package playtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// failedRun runs the sample suite on a negative tick count, which fails,
// and returns the run to export from root.
func failedRun(t *testing.T, root string) Run {
	t.Helper()
	data := []byte("-2\n")
	c, _, err := sampleSuite().RunData(t.Context(), "negative", data)
	if err != nil || c.Failure == "" {
		t.Fatal(c, err)
	}
	return Run{
		Project: "sample", Root: root, Case: c, Scenario: data,
		Path:   filepath.Join(root, "scenarios", "negative.json"),
		Inputs: []File{{Name: "level", Path: filepath.Join(root, "levels", "one.json"), Data: []byte(`{"rooms":3}`)}},
		Replay: "go run ./cmd/sample -replay negative.json",
	}
}

func TestExportIsDeterministicAndReplays(t *testing.T) {
	root := t.TempDir()
	run := failedRun(t, root)
	first, err := Export(run, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := Export(failedRun(t, root), ExportOptions{})
	if err != nil || !bytes.Equal(first, again) {
		t.Fatalf("same run exported differently:\n%s\n%s", first, again)
	}
	if bytes.Contains(first, []byte(root)) {
		t.Fatalf("bundle contains the module root:\n%s", first)
	}
	b, err := OpenBundle(first, "sample")
	if err != nil {
		t.Fatal(err)
	}
	if b.Scenario.Path != "scenarios/negative.json" || b.Inputs[0].Path != "levels/one.json" || b.Build.Playtest != Version() || Version() == "" {
		t.Fatalf("%+v", b)
	}
	if level, err := b.Input("level"); err != nil || string(level) != `{"rooms":3}` {
		t.Fatal(string(level), err)
	}
	if _, err := b.Input("missing"); err == nil {
		t.Fatal("missing input found")
	}
	// Another checkout at another path reproduces the same mismatch.
	r, err := Replay(t.Context(), b, sampleSuite(), t.TempDir())
	if err != nil || !r.Reproduced || r.Actual != run.Case || r.Expected != run.Case {
		t.Fatalf("%+v %v", r, err)
	}
	// Code that now fails elsewhere does not reproduce it.
	changed := sampleSuite()
	changed.Simulate = func(_ context.Context, n int, c *Case) error {
		c.Step, c.Action, c.Tick = 2, "Retreat", uint64(-n)
		return errors.New("negative tick count")
	}
	r, err = Replay(t.Context(), b, changed, root)
	if err != nil || r.Reproduced || len(r.Differences) != 3 || !strings.HasPrefix(r.Differences[0], `step: bundle "1", replay "2"`) {
		t.Fatalf("%+v %v", r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Replay(ctx, b, sampleSuite(), root); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestExportRefuses(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("SAMPLE_TOKEN", "opaque-value-123")
	for _, c := range []struct {
		want string
		edit func(*Run)
	}{
		{"did not fail", func(r *Run) { r.Case.Failure = "" }},
		{"missing project", func(r *Run) { r.Project = "" }},
		{"missing project or module root", func(r *Run) { r.Root = "" }},
		{"differs from the one the case ran", func(r *Run) { r.Scenario = []byte("-3") }},
		{"not UTF-8", func(r *Run) { r.Inputs[0].Data = []byte{0xff} }},
		{"repeated input name", func(r *Run) { r.Inputs = append(r.Inputs, r.Inputs[0]) }},
		{"invalid or repeated input name", func(r *Run) { r.Inputs[0].Name = "../x" }},
		{"level contains a credential;", func(r *Run) { r.Inputs[0].Data = []byte(`{"key":"sk-ant-api03-abcdefghijklmnop"}`) }},
		{"credential from the environment", func(r *Run) { r.Inputs[0].Data = []byte(`{"key":"opaque-value-123"}`) }},
		{"home directory path", func(r *Run) { r.Inputs[0].Data = []byte(`{"from":"/home/alice/level.json"}`) }},
		{"home directory path", func(r *Run) { r.Inputs[0].Data = []byte(`{"from":"C:\\Users\\alice\\level.json"}`) }},
		{"home directory path", func(r *Run) { r.Inputs[0].Data = []byte(`{"log":"{\"from\":\"C:\\\\Users\\\\alice\"}"}`) }},
		{"absolute local path", func(r *Run) { r.Inputs[0].Data = []byte(`{"from":"` + root + `"}`) }},
		{"input name contains a credential", func(r *Run) { r.Inputs[0].Name = "ghp_abcdefghijklmnopqrstuvwx" }},
		{"contains a credential", func(r *Run) { r.Inputs[0].Data = []byte("Authorization: Basic abc") }},
	} {
		run := failedRun(t, root)
		c.edit(&run)
		data, err := Export(run, ExportOptions{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %q\n%s", err, c.want, data)
		}
	}
}

func TestRedactor(t *testing.T) {
	// The test scratch directory can itself be under /home or /Users.
	// Put both siblings under the same explicit home on every host.
	home := filepath.Join(t.TempDir(), "alice")
	root := filepath.Join(home, "game")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MY_SERVICE_KEY", "plain-looking-value")
	t.Setenv("SHORT_TOKEN", "abc")
	r := newRedactor(root)
	for in, want := range map[string]string{
		"ANTHROPIC_API_KEY=sk-ant-api03-0123456789abcdef":                     "ANTHROPIC_API_KEY=[redacted]",
		"GITHUB_TOKEN=ghp_0123456789abcdefghijABCDEFGHIJ":                     "GITHUB_TOKEN=[redacted]",
		"use ghp_0123456789abcdefghijABCDEFGHIJ now":                          "use [redacted] now",
		"Authorization: Bearer abc.def.ghi":                                   "Authorization: [redacted]",
		"curl -H 'authorization: token xyz' url":                              "curl -H 'authorization: [redacted]",
		"Bearer eyJhbGciOiJIUzI1NiJ9":                                         "Bearer [redacted]",
		`{"api_key": "hunter2", "n": 1}`:                                      `{"api_key": "[redacted]", "n": 1}`,
		"X-Api-Key: abc123":                                                   "X-Api-Key: [redacted]",
		"password=hunter2;":                                                   "password=[redacted];",
		"key AKIAABCDEFGHIJKLMNOP":                                            "key [redacted]",
		"slack xoxb-1234567890-abc":                                           "slack [redacted]",
		"value plain-looking-value here":                                      "value [redacted] here",
		"short abc stays":                                                     "short abc stays",
		"-----BEGIN RSA PRIVATE KEY-----\nMII\n-----END RSA PRIVATE KEY-----": "[redacted]",
		"read " + root + "/levels/one.json":                                   "read levels/one.json",
		"in " + root + ".":                                                    "in ..",
		"other " + root + "-copy/x":                                           "other ~/game-copy/x",
		"cd " + home + "/notes.txt":                                           "cd ~/notes.txt",
		"at " + home:                                                          "at ~",
		"/home/bob/.ssh/id_ed25519":                                           "~/.ssh/id_ed25519",
		"/var/home/bob/x":                                                     "~/x",
		"/Users/carol/Library":                                                "~/Library",
		`C:\Users\dave\AppData`:                                               `~\AppData`,
		`{"path":"C:\\Users\\dave\\AppData"}`:                                 `{"path":"~\\AppData"}`,
		"expected lit cellar":                                                 "expected lit cellar",
	} {
		if got := r.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
	if leak := r.Leaks("expected lit cellar"); leak != "" {
		t.Fatal(leak)
	}
}

// A secret in quotes goes up to the quote that closes it, also in JSON that is
// a string in other JSON.
func TestRedactorQuotedSecrets(t *testing.T) {
	r := &redactor{}
	for in, want := range map[string]string{
		`{"user":"al","password":"correct horse battery staple","n":1}`:           `{"user":"al","password":"[redacted]","n":1}`,
		`password: "hunter2, swordfish" ok`:                                       `password: "[redacted]" ok`,
		`{'secret': 'two words', 'n': 1}`:                                         `{'secret': '[redacted]', 'n': 1}`,
		`{"token":"abc\"def ghi","n":1}`:                                          `{"token":"[redacted]","n":1}`,
		`body "{\"token\":\"hunter2hunter2\",\"n\":\"x\"}"`:                       `body "{\"token\":\"[redacted]\",\"n\":\"x\"}"`,
		`"{\\\"token\\\": \\\"a b\\\", \\\"n\\\": 1}"`:                            `"{\\\"token\\\": \\\"[redacted]\\\", \\\"n\\\": 1}"`,
		`body "{\"token\":12345}"`:                                                `body "{\"token\":[redacted]"`,
		`{"password":"","n":"x"}`:                                                 `{"password":"","n":"x"}`,
		`{"password":"cut of`:                                                     `{"password":"[redacted]`,
		"token: Bearer abcdefgh.hunter2":                                          "token: [redacted] [redacted]",
		"secret: \"-----BEGIN PRIVATE KEY-----\nMII\n-----END PRIVATE KEY-----\"": `secret: "[redacted]"`,
		"password=hunter2; token=swordfish&n=1":                                   "password=[redacted]; token=[redacted]&n=1",
		`DB_PASSWORD="correct horse" next`:                                        `DB_PASSWORD=[redacted] next`,
		`{"Authorization":"Token hunter2","n":1}`:                                 `{"Authorization":"[redacted]","n":1}`,
		`{"password":"a b","api_key":"c d"}`:                                      `{"password":"[redacted]","api_key":"[redacted]"}`,
	} {
		got := r.Text(in)
		if got != want {
			t.Errorf("Text(%s)\n got %s\nwant %s", in, got, want)
		}
		if again := r.Text(got); again != got {
			t.Errorf("Text(%s) = %s, want no change", got, again)
		}
	}
}

// TestRedactorWindowsPaths finds the project and the home directory of a
// Windows computer as they are and in JSON.
func TestRedactorWindowsPaths(t *testing.T) {
	r := &redactor{roots: quoted([]string{`D:\games\lamps`}), homes: quoted([]string{`E:\people\Ana Maria`})}
	for in, want := range map[string]string{
		`D:\games\lamps\levels\one.json`:           `levels\one.json`,
		`{"from":"D:\\games\\lamps\\one.json"}`:    `{"from":"one.json"}`,
		`{"from":"D:\\games\\lamps"}`:              `{"from":"."}`,
		`E:\people\Ana Maria\notes.txt`:            `~/notes.txt`,
		`{"from":"E:\\people\\Ana Maria\\a.txt"}`:  `{"from":"~/a.txt"}`,
		`{"from":"D:\\games\\lamps-copy\\a.json"}`: `{"from":"D:\\games\\lamps-copy\\a.json"}`,
	} {
		if got := r.Text(in); got != want {
			t.Errorf("Text(%s) = %s, want %s", in, got, want)
		}
		if r.Leaks(in) == "" && in != want {
			t.Errorf("Leaks(%s) finds nothing", in)
		}
	}
}

// seal re-encodes a bundle after edit, with or without a fresh digest.
func seal(t *testing.T, data []byte, reseal bool, edit func(*Bundle)) []byte {
	t.Helper()
	var b Bundle
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	edit(&b)
	if reseal {
		out, err := b.Seal()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOpenBundleRejects(t *testing.T) {
	root := t.TempDir()
	data, err := Export(failedRun(t, root), ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Whitespace does not change the digest.
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBundle(compact.Bytes(), "sample"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		data []byte
		want string
	}{
		{[]byte("{}{}"), "invalid bundle"},
		{append(bytes.Clone(data), '}'), "invalid bundle"},
		{append(bytes.Clone(data), ']'), "invalid bundle"},
		{append(bytes.Clone(bytes.TrimSuffix(bytes.TrimSpace(data), []byte("}"))), `,"extra":1}`...), "invalid bundle"},
		{bytes.Repeat([]byte(" "), MaxBundleBytes+1), "larger than"},
		{data[:len(data)/2], "invalid bundle"},
		{seal(t, data, true, func(b *Bundle) { b.Format = "other" }), "not a regression bundle"},
		{seal(t, data, false, func(b *Bundle) { b.Mismatch.Hash = "00" }), "digest does not match"},
		{seal(t, data, false, func(b *Bundle) { b.Digest = "" }), "digest does not match"},
		{seal(t, data, true, func(b *Bundle) { b.Project = "lamps" }), `for project "lamps", not "sample"`},
		{seal(t, data, true, func(b *Bundle) { b.Build.Playtest = "v0.0.1" }), "exported with playtest v0.0.1, this is " + Version()},
		{seal(t, data, true, func(b *Bundle) { b.Mismatch.Failure = "" }), "records no failed case"},
		{seal(t, data, true, func(b *Bundle) { b.Scenario.Name = "other" }), "not the failed case's"},
		{seal(t, data, true, func(b *Bundle) { b.Mismatch.ScenarioHash = "00" }), "scenario hash differs"},
		{seal(t, data, true, func(b *Bundle) { b.Scenario.Data = "-3" }), "input negative does not match its hash"},
		{seal(t, data, true, func(b *Bundle) { b.Inputs[0].Data = "{}" }), "input level does not match its hash"},
		{seal(t, data, true, func(b *Bundle) { b.Inputs[0].Path = "/home/alice/one.json" }), "not relative"},
		{seal(t, data, true, func(b *Bundle) { b.Inputs[0].Path = "../one.json" }), "not relative"},
		{seal(t, data, true, func(b *Bundle) { b.Inputs[0].Path = `levels\one.json` }), "not relative"},
		{seal(t, data, true, func(b *Bundle) { b.Inputs = append(b.Inputs, b.Inputs[0]) }), "repeated input"},
	}
	for _, c := range cases {
		_, err := OpenBundle(c.data, "sample")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("got %v, want %q", err, c.want)
		}
	}
}

func TestBuildLabel(t *testing.T) {
	for _, c := range []struct {
		b    Build
		want string
	}{
		{Build{}, "unknown"},
		{Build{Revision: "0123456789abcdef"}, "0123456789ab"},
		{Build{Revision: "abc", Modified: true}, "abc+dirty"},
	} {
		if got := c.b.Label(); got != c.want {
			t.Errorf("%+v: %q", c.b, got)
		}
	}
}

func TestModuleRoot(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module example\n")
	dir := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := ModuleRoot(dir); err != nil || got != root {
		t.Fatal(got, err)
	}
	if b := CurrentBuild(root); b.Revision != "" || b.Playtest != Version() || b.Go == "" {
		t.Fatalf("untracked module has a revision: %+v", b)
	}
}
