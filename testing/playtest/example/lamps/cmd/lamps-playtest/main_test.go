package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/testing/playtest"
	"github.com/trogonengine/trogon/testing/playtest/example/lamps"
)

const (
	scenePath = "../../testdata/scene.json"
	dir       = "../../testdata/scenarios"
)

func cli(t *testing.T, ctx context.Context, args ...string) ([]playtest.Case, error) {
	t.Helper()
	var out, diag bytes.Buffer
	err := run(ctx, append([]string{"-scene", scenePath, "-dir", dir}, args...), &out, &diag)
	var cases []playtest.Case
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		var c playtest.Case
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, c)
	}
	return cases, err
}

func openScene(t *testing.T) *lamps.Scene {
	t.Helper()
	data, err := os.ReadFile(scenePath)
	if err != nil {
		t.Fatal(err)
	}
	s, err := lamps.DecodeScene(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestCLIAndEditorAgree runs the same portable scenarios through the
// command line and through the editor-facing Lab on the open scene. Both
// must report the same first failed action, seed, tick and hash.
func TestCLIAndEditorAgree(t *testing.T) {
	cases, err := cli(t, t.Context())
	if err == nil || err.Error() != "failed scenarios: 1 of 3" {
		t.Fatal(err)
	}
	if len(cases) != 3 {
		t.Fatal(cases)
	}
	lab := lamps.Lab{Project: lamps.Default(), Scene: openScene(t)}
	for _, want := range cases {
		data, err := os.ReadFile(filepath.Join(dir, want.Name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := lab.Run(t.Context(), want.Name, data)
		if err != nil || got != want {
			t.Fatalf("%s: editor %+v %v, CLI %+v", want.Name, got, err, want)
		}
		if want.Hash == "" || want.ScenarioHash == "" {
			t.Fatalf("%s: missing hash %+v", want.Name, want)
		}
	}
	storm := cases[2]
	if storm.Name != "storm" || storm.Failure != "expected lit cellar" || storm.Step != 5 || storm.Action != "wait" ||
		storm.Predicate != "lit" || storm.Seed != 1 || storm.Tick != 45 || storm.Previous != "toggle,wait,toggle,flicker" {
		t.Fatalf("first failure %+v", storm)
	}
	// The same steps under another seed flicker a different lamp and pass.
	if evening := cases[0]; evening.Name != "evening" || evening.Failure != "" || evening.Seed != 7 || evening.Tick != 46 {
		t.Fatalf("evening %+v", evening)
	}
	// A repeated run reproduces the hash.
	again, _ := cli(t, t.Context(), "-scenario", "storm")
	if len(again) != 1 || again[0] != storm {
		t.Fatal(again, storm)
	}
}

// TestEditorRunsUnsavedScene shows the Lab reads the open document, not
// the saved file: lighting the cellar in the editor makes storm pass.
func TestEditorRunsUnsavedScene(t *testing.T) {
	scene := openScene(t)
	scene.Lamps["cellar"] = true
	scene.Lamps["hall"] = true
	data, err := os.ReadFile(filepath.Join(dir, "storm.json"))
	if err != nil {
		t.Fatal(err)
	}
	// With hall already lit, the first toggle turns it off and fails.
	c, err := lamps.Lab{Project: lamps.Default(), Scene: scene}.Run(t.Context(), "storm", data)
	if err != nil || c.Step != 1 || c.Action != "toggle" || c.Tick != 1 || c.Failure == "" {
		t.Fatal(c, err)
	}
}

func TestCLICancelled(t *testing.T) {
	before, err := os.ReadFile(scenePath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cases, err := cli(t, ctx)
	if !errors.Is(err, context.Canceled) || len(cases) != 0 {
		t.Fatal(cases, err)
	}
	after, err := os.ReadFile(scenePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("scene file changed", err)
	}
}

func TestCLIRequests(t *testing.T) {
	ctx := t.Context()
	var out bytes.Buffer
	for _, args := range [][]string{
		{"extra"},
		{"-scene", "missing.json"},
		{"-scene", "../../testdata/scenarios/storm.json", "-dir", dir},
		{"-scene", scenePath, "-dir", "missing"},
		{"-scene", scenePath, "-dir", dir, "-scenario", "../x"},
		{"-bogus"},
	} {
		if err := run(ctx, args, &out, &out); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	cases, err := cli(t, ctx, "-scenario", "porch")
	if err != nil || len(cases) != 1 || cases[0].Failure != "" {
		t.Fatal(cases, err)
	}
}

// exportStorm runs every scenario with -export into dir and returns the
// storm case, the first failure, and the bundle.
func exportStorm(t *testing.T, dir string, args ...string) (playtest.Case, []byte) {
	t.Helper()
	path := filepath.Join(dir, "storm.regression.json")
	cases, err := cli(t, t.Context(), append([]string{"-export", path}, args...)...)
	if err == nil || err.Error() != "failed scenarios: 1 of 3" || len(cases) != 3 || cases[2].Name != "storm" {
		t.Fatal(cases, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return cases[2], data
}

// checkout copies the module's tracked and new, unignored files to a new
// directory, as a second developer's clone would have them.
func checkout(t *testing.T, root, dst string) {
	t.Helper()
	var files []string
	if out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output(); err == nil {
		files = strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	} else {
		// Without git, copy the tree.
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.Name() == ".git" {
				return cmp.Or(err, fs.SkipDir)
			}
			if d.Type().IsRegular() {
				rel, err := filepath.Rel(root, path)
				files = append(files, filepath.ToSlash(rel))
				return err
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	copied := 0
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, f))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted in the working tree
		}
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dst, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		copied++
	}
	if copied == 0 {
		t.Fatal("nothing to copy")
	}
}

// TestSecondCheckoutReproduces exports the storm failure, copies the
// module to another absolute path and runs the bundle's own replay
// command there. The replay reports the same first mismatch: action,
// tick and hash.
func TestSecondCheckoutReproduces(t *testing.T) {
	gocmd, err := exec.LookPath("go")
	if err != nil {
		gocmd = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	root, err := playtest.ModuleRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	storm, data := exportStorm(t, t.TempDir())
	// The same run exports the same bytes.
	if _, again := exportStorm(t, t.TempDir()); !bytes.Equal(data, again) {
		t.Fatalf("export is not deterministic:\n%s\n%s", data, again)
	}
	if bytes.Contains(data, []byte(root)) {
		t.Fatalf("bundle names the checkout:\n%s", data)
	}
	b, err := playtest.OpenBundle(data, "lamps")
	if err != nil {
		t.Fatal(err)
	}
	if b.Mismatch != storm || b.Scenario.Path != "testing/playtest/example/lamps/testdata/scenarios/storm.json" ||
		b.Inputs[0].Path != "testing/playtest/example/lamps/testdata/scene.json" {
		t.Fatalf("%+v", b)
	}

	second := filepath.Join(t.TempDir(), "another", "developer", "trogon")
	checkout(t, root, second)
	if err := os.WriteFile(filepath.Join(second, "storm.regression.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	// Run the recorded command: environment assignments, then go and
	// its arguments.
	words := strings.Fields(b.Replay)
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GOFLAGS=") // a test -timeout is not a go run flag
	})
	for len(words) > 0 && strings.Contains(words[0], "=") {
		env, words = append(env, words[0]), words[1:]
	}
	if len(words) < 2 || words[0] != "go" {
		t.Fatalf("replay command %q", b.Replay)
	}
	cmd := exec.CommandContext(t.Context(), gocmd, words[1:]...)
	cmd.Dir, cmd.Env = second, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, stderr.Bytes())
	}
	var r playtest.Reproduction
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err, string(out))
	}
	got := r.Actual
	if !r.Reproduced || len(r.Differences) != 0 || got.Action != "wait" || got.Tick != 45 || got.Hash != storm.Hash ||
		got != storm || got.Step != 5 || got.Seed != 1 {
		t.Fatalf("second checkout did not reproduce %+v:\n%s", storm, out)
	}
	if bytes.Contains(out, []byte(second)) || bytes.Contains(out, []byte(root)) {
		t.Fatalf("replay output names a checkout:\n%s", out)
	}
}

func TestReadSuggestionRequiresOneObject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "suggestion.json")
	for _, data := range []string{`null`, `{"agent":"writer"}}`, `{"agent":"writer"}]`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSuggestion(path); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}

// TestExportRedacts exports a run whose scene and scenarios live in the
// home directory, whose environment holds credentials and whose
// suggestion carries a prompt and model reply quoting them. The bundle
// keeps none of them by default; with -include-conversation it keeps
// the prompt and reply but still no credential or home path.
func TestExportRedacts(t *testing.T) {
	home := filepath.Join(t.TempDir(), "alice")
	game := filepath.Join(home, "games", "lamps")
	t.Setenv("HOME", home)
	const (
		anthropic = "sk-ant-api03-FAKEfake0123456789FAKEfake"
		github    = "ghp_FAKEfake0123456789FAKEfake0123456789"
		bearer    = "eyFAKE.payload.signature"
	)
	t.Setenv("ANTHROPIC_API_KEY", anthropic)
	t.Setenv("GITHUB_TOKEN", github)
	for _, name := range []string{"scene.json", "scenarios/storm.json"} {
		data, err := os.ReadFile(filepath.Join("../../testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(game, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	suggestion, err := json.Marshal(playtest.Suggestion{
		Agent: "claude-code",
		Prompt: "PROMPT-MARKER: test that the cellar stays lit. ANTHROPIC_API_KEY=" + anthropic +
			", project in " + game + " and ~/notes in /home/alice/notes.md",
		Reply: "REPLY-MARKER: I read " + home + "/.config/gh/hosts.yml with GITHUB_TOKEN " + github +
			"\nAuthorization: Bearer " + bearer + "\n{\"api_key\": \"" + anthropic + "\"}",
	})
	if err != nil {
		t.Fatal(err)
	}
	sugg := filepath.Join(home, "suggestion.json")
	if err := os.WriteFile(sugg, suggestion, 0o600); err != nil {
		t.Fatal(err)
	}
	export := func(extra ...string) []byte {
		t.Helper()
		path := filepath.Join(t.TempDir(), "storm.json")
		args := append([]string{"-scene", filepath.Join(game, "scene.json"), "-dir", filepath.Join(game, "scenarios"),
			"-export", path, "-suggestion", sugg}, extra...)
		var out bytes.Buffer
		if err := run(t.Context(), args, &out, &out); err == nil || err.Error() != "failed scenarios: 1 of 1" {
			t.Fatal(err, out.String())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{anthropic, github, bearer, "FAKE", home, "/home/alice", "alice", "hosts.yml\"", game} {
			if bytes.Contains(data, []byte(secret)) {
				t.Fatalf("bundle contains %q:\n%s", secret, data)
			}
		}
		// The redacted bundle still replays.
		var replayed bytes.Buffer
		if err := run(t.Context(), []string{"-replay", path}, &replayed, &replayed); err != nil {
			t.Fatal(err, replayed.String())
		}
		return data
	}

	data := export()
	for _, kept := range []string{"PROMPT-MARKER", "REPLY-MARKER", "prompt", "reply"} {
		if bytes.Contains(data, []byte(kept)) {
			t.Fatalf("default bundle keeps %q:\n%s", kept, data)
		}
	}
	b, err := playtest.OpenBundle(data, "lamps")
	if err != nil || b.Suggestion == nil || *b.Suggestion != (playtest.Suggestion{Agent: "claude-code"}) ||
		b.Scenario.Path != "storm.json" || b.Inputs[0].Path != "scene.json" {
		t.Fatalf("%+v %v", b, err)
	}

	b, err = playtest.OpenBundle(export("-include-conversation"), "lamps")
	if err != nil {
		t.Fatal(err)
	}
	s := b.Suggestion
	if !strings.HasPrefix(s.Prompt, "PROMPT-MARKER: test that the cellar stays lit. ANTHROPIC_API_KEY=[redacted] project in ~/games/lamps") ||
		!strings.Contains(s.Prompt, "~/notes.md") ||
		s.Reply != "REPLY-MARKER: I read ~/.config/gh/hosts.yml with GITHUB_TOKEN [redacted]\nAuthorization: [redacted]\n{\"api_key\": \"[redacted]\"}" {
		t.Fatalf("%+v", s)
	}

	// A scenario that itself holds a credential cannot be rewritten
	// without changing the replay, so it is not exported.
	leak := filepath.Join(game, "scenarios", "leak.json")
	if err := os.WriteFile(leak, []byte(`{"seed":1,"steps":[{"action":"toggle","target":"`+github+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "leak.json")
	var out bytes.Buffer
	err = run(t.Context(), []string{"-scene", filepath.Join(game, "scene.json"), "-dir", filepath.Join(game, "scenarios"),
		"-scenario", "leak", "-export", path}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "contains a credential") {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("leaking bundle written", err)
	}
}

// TestReplayRejectsTampered edits an exported bundle. A wrong version,
// an edit without a fresh digest or an input that no longer matches its
// hash is rejected before the replay; a different expected state hash
// replays and reports the difference.
func TestReplayRejectsTampered(t *testing.T) {
	dir := t.TempDir()
	_, data := exportStorm(t, dir)
	edits := 0
	edit := func(reseal bool, change func(*playtest.Bundle)) string {
		var b playtest.Bundle
		if err := json.Unmarshal(data, &b); err != nil {
			t.Fatal(err)
		}
		change(&b)
		out, err := json.Marshal(b)
		if reseal {
			out, err = b.Seal()
		}
		if err != nil {
			t.Fatal(err)
		}
		edits++
		path := filepath.Join(dir, fmt.Sprintf("edited-%d.json", edits))
		if err := os.WriteFile(path, out, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	replay := func(path string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), []string{"-replay", path}, &out, &out)
		return out.String(), err
	}
	for _, c := range []struct {
		path, want string
	}{
		{edit(true, func(b *playtest.Bundle) { b.Build.Playtest = "v0.0.1" }),
			"bundle was exported with playtest v0.0.1, this is " + playtest.Version() + "; check out revision"},
		{edit(false, func(b *playtest.Bundle) { b.Mismatch.Hash = strings.Repeat("0", 64) }),
			"bundle digest does not match its contents; it was edited or truncated after export"},
		{edit(true, func(b *playtest.Bundle) { b.Inputs[0].Data = `{"lamps":{"cellar":true}}` }),
			"bundle input scene does not match its hash"},
		{edit(true, func(b *playtest.Bundle) { b.Project = "waterworks" }), `bundle is for project "waterworks", not "lamps"`},
		{edit(true, func(b *playtest.Bundle) { b.Inputs[0].Name = "level" }), `bundle has no input "scene"`},
		{filepath.Join(dir, "missing.json"), "cannot open bundle"},
	} {
		if out, err := replay(c.path); err == nil || !strings.HasPrefix(err.Error(), c.want) || out != "" {
			t.Errorf("got %v, want %q\n%s", err, c.want, out)
		}
	}
	// A bundle whose recorded state hash is wrong replays and differs.
	out, err := replay(edit(true, func(b *playtest.Bundle) { b.Mismatch.Hash = strings.Repeat("0", 64) }))
	var r playtest.Reproduction
	if err == nil || err.Error() != "replay differs from the bundle in 1 fields" || json.Unmarshal([]byte(out), &r) != nil ||
		r.Reproduced || len(r.Differences) != 1 || !strings.HasPrefix(r.Differences[0], `hash: bundle "000`) {
		t.Fatal(err, out)
	}
	var diag bytes.Buffer
	for _, args := range [][]string{
		{"-replay", filepath.Join(dir, "storm.regression.json"), "-scenario", "storm"},
		{"-include-conversation"},
		{"-suggestion", "x.json"},
		{"-export", filepath.Join(dir, "x.json"), "-suggestion", filepath.Join(dir, "missing.json")},
		{"-export", filepath.Join(dir, "x.json"), "-suggestion", filepath.Join(dir, "storm.regression.json")},
		{"-scene", scenePath, "-dir", dir, "-scenario", "porch"},
	} {
		if err := run(t.Context(), args, &diag, &diag); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	// Nothing failed, so there is nothing to export.
	if _, err := cli(t, t.Context(), "-scenario", "porch", "-export", filepath.Join(dir, "porch.json")); err == nil ||
		err.Error() != "no failed scenario to export" {
		t.Fatal(err)
	}
}
