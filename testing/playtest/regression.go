package playtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"unicode/utf8"
)

// version names how this package replays a bundle. Change it when a bundle
// recorded before may replay differently; engine releases leave it alone.
const version = "v0.1.1"

// Version is the replay version that a bundle must match.
func Version() string { return version }

// BundleFormat identifies a regression bundle.
const BundleFormat = "trogon-playtest-regression"

// MaxBundleBytes caps a bundle file.
const MaxBundleBytes = 16 << 20

// Bundle is a portable regression: everything another checkout needs to
// replay a failed case and compare its first mismatch. Paths are relative
// to the module root, and free text is redacted (see [Export]).
type Bundle struct {
	Format   string  `json:"format"`
	Project  string  `json:"project"`
	Build    Build   `json:"build"`
	Replay   string  `json:"replay"`           // command that replays the bundle
	Scenario Input   `json:"scenario"`         // named after the case
	Inputs   []Input `json:"inputs,omitempty"` // other inputs the replay reads, by name
	Mismatch Case    `json:"mismatch"`         // the first failed step: action, tick, hash
	// Suggestion records where the scenario came from. Prompt and reply
	// are kept only on request.
	Suggestion *Suggestion `json:"suggestion,omitempty"`
	// Digest is the SHA-256 of the bundle's JSON encoding with an empty
	// digest. It detects edits and truncation, not forgery.
	Digest string `json:"digest"`
}

// Input is one file a replay reads, as the run read it.
type Input struct {
	Name   string `json:"name"`
	Path   string `json:"path"` // slash-separated, relative to the module root
	SHA256 string `json:"sha256"`
	Data   string `json:"data"` // UTF-8 text
}

// Suggestion is the agent request that produced a scenario.
type Suggestion struct {
	Agent  string `json:"agent,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Reply  string `json:"reply,omitempty"`
}

// Build identifies the code that ran. Only the playtest version must
// match for a replay; other differences are listed in the result.
type Build struct {
	Playtest string            `json:"playtest"`
	Go       string            `json:"go"`
	Revision string            `json:"revision,omitempty"`
	Modified bool              `json:"modified,omitempty"`
	Modules  map[string]string `json:"modules,omitempty"` // dependency path to version
}

// Label is the short form of the revision.
func (b Build) Label() string {
	if b.Revision == "" {
		return "unknown"
	}
	label := b.Revision[:min(12, len(b.Revision))]
	if b.Modified {
		label += "+dirty"
	}
	return label
}

// CurrentBuild describes this binary and the module checked out at root.
// Binaries from go run and go test carry no revision, so it asks git, if
// root's go.mod is tracked. Only tracked files count as modified.
func CurrentBuild(root string) Build {
	b := Build{Playtest: Version(), Go: runtime.Version()}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Revision = s.Value
			case "vcs.modified":
				b.Modified = s.Value == "true"
			}
		}
		for _, dep := range info.Deps {
			v := dep.Version
			if r := dep.Replace; r != nil {
				// A local replacement is a file system path.
				v = "local"
				if r.Version != "" {
					v = r.Path + "@" + r.Version
				}
			}
			if b.Modules == nil {
				b.Modules = map[string]string{}
			}
			b.Modules[dep.Path] = v
		}
	}
	if b.Revision != "" || root == "" {
		return b
	}
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := git("ls-files", "--error-unmatch", "go.mod"); err != nil {
		return b
	}
	if rev, err := git("rev-parse", "HEAD"); err == nil {
		b.Revision = rev
		status, err := git("status", "--porcelain", "--untracked-files=no")
		b.Modified = err != nil || status != ""
	}
	return b
}

// ModuleRoot returns the nearest directory at or above dir with a go.mod.
func ModuleRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && info.Mode().IsRegular() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the working directory")
		}
		dir = parent
	}
}

// File is a replay input as a run read it. Path may be absolute.
type File struct {
	Name string
	Path string
	Data []byte
}

// Run is a failed run to export.
type Run struct {
	Project    string
	Root       string // module root; paths below it are recorded relative to it
	Case       Case   // the first failed case
	Scenario   []byte // the scenario as run
	Path       string // where the scenario was read from
	Inputs     []File
	Suggestion *Suggestion
	Replay     string // replay command; name the bundle by its base name
}

// ExportOptions select what a bundle may carry beyond the replay.
type ExportOptions struct {
	// Conversation keeps the suggestion's prompt and model reply.
	// Credentials and home paths are removed from them either way.
	Conversation bool
}

// Export encodes a failed run as a bundle. The same run exports the same
// bytes. Free text loses credentials (environment values named like keys,
// tokens or passwords, Authorization headers, known token formats) and
// absolute paths: those in the module become relative and other home
// directories become ~. Prompts and model replies are left out unless
// opts.Conversation is set. Scenario and input data must replay byte for
// byte, so data that contains a credential or a local path is refused.
func Export(r Run, opts ExportOptions) ([]byte, error) {
	if r.Case.Failure == "" {
		return nil, errors.New("the case did not fail; nothing to export")
	}
	if r.Project == "" || r.Root == "" {
		return nil, errors.New("missing project or module root")
	}
	red := newRedactor(r.Root)
	b := Bundle{
		Format:   BundleFormat,
		Project:  r.Project,
		Build:    CurrentBuild(r.Root),
		Replay:   red.Text(r.Replay),
		Mismatch: redactCase(red, r.Case),
	}
	var err error
	if b.Scenario, err = input(red, r.Root, File{Name: r.Case.Name, Path: r.Path, Data: r.Scenario}); err != nil {
		return nil, err
	}
	if b.Scenario.SHA256 != r.Case.ScenarioHash {
		return nil, errors.New("the scenario differs from the one the case ran")
	}
	names := map[string]bool{}
	for _, f := range r.Inputs {
		if !validName(f.Name) || names[f.Name] {
			return nil, errors.New("invalid or repeated input name")
		}
		names[f.Name] = true
		in, err := input(red, r.Root, f)
		if err != nil {
			return nil, err
		}
		b.Inputs = append(b.Inputs, in)
	}
	if s := r.Suggestion; s != nil {
		b.Suggestion = &Suggestion{Agent: red.Text(s.Agent)}
		if opts.Conversation {
			b.Suggestion.Prompt, b.Suggestion.Reply = red.Text(s.Prompt), red.Text(s.Reply)
		}
	}
	return b.Seal()
}

func input(red *redactor, root string, f File) (Input, error) {
	if red.Leaks(f.Name) != "" {
		return Input{}, errors.New("an input name contains a credential")
	}
	if !utf8.Valid(f.Data) {
		return Input{}, fmt.Errorf("input %s is not UTF-8 text", f.Name)
	}
	if leak := red.Leaks(string(f.Data)); leak != "" {
		return Input{}, fmt.Errorf("input %s contains %s; remove it before exporting", f.Name, leak)
	}
	return Input{Name: f.Name, Path: red.Text(relative(root, f.Path)), SHA256: digest(f.Data), Data: string(f.Data)}, nil
}

// relative returns path relative to root, or only its base name when it
// lies outside root.
func relative(root, path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err == nil {
		for _, r := range spellings(root) {
			for _, p := range []string{abs, resolve(abs)} {
				if rel, err := filepath.Rel(r, p); err == nil && filepath.IsLocal(rel) {
					return filepath.ToSlash(rel)
				}
			}
		}
	}
	return filepath.Base(path)
}

func redactCase(red *redactor, c Case) Case {
	for _, s := range []*string{&c.Name, &c.Action, &c.Predicate, &c.Previous, &c.Failure} {
		*s = red.Text(*s)
	}
	return c
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Seal sets the digest and returns the bundle's file contents.
func (b *Bundle) Seal() ([]byte, error) {
	b.Digest = ""
	data, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	b.Digest = digest(data)
	out, err := json.MarshalIndent(b, "", "  ")
	return append(out, '\n'), err
}

// OpenBundle decodes a bundle for project and checks it before replay:
// its format, digest, playtest version, relative paths and input hashes.
func OpenBundle(data []byte, project string) (*Bundle, error) {
	if len(data) > MaxBundleBytes {
		return nil, errors.New("bundle is larger than 16 MiB")
	}
	var b Bundle
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return nil, errors.New("invalid bundle: not a single JSON object with known fields")
	}
	if b.Format != BundleFormat {
		return nil, fmt.Errorf("not a regression bundle: format %q, want %q", b.Format, BundleFormat)
	}
	want := b.Digest
	if _, err := b.Seal(); err != nil || b.Digest != want {
		return nil, errors.New("bundle digest does not match its contents; it was edited or truncated after export")
	}
	if b.Project != project {
		return nil, fmt.Errorf("bundle is for project %q, not %q", b.Project, project)
	}
	if v := Version(); b.Build.Playtest != v {
		return nil, fmt.Errorf("bundle was exported with playtest %s, this is %s; check out revision %s to replay it",
			b.Build.Playtest, v, b.Build.Label())
	}
	if !validName(b.Mismatch.Name) || b.Mismatch.Failure == "" {
		return nil, errors.New("bundle records no failed case")
	}
	if b.Scenario.Name != b.Mismatch.Name {
		return nil, errors.New("bundle scenario is not the failed case's")
	}
	if b.Scenario.SHA256 != b.Mismatch.ScenarioHash {
		return nil, errors.New("bundle scenario hash differs from the failed case's")
	}
	names := map[string]bool{}
	for i, in := range slices.Concat([]Input{b.Scenario}, b.Inputs) {
		if i > 0 && (!validName(in.Name) || names[in.Name]) {
			return nil, fmt.Errorf("bundle has an invalid or repeated input name %q", in.Name)
		}
		names[in.Name] = i > 0
		if in.Path != "" && (!filepath.IsLocal(filepath.FromSlash(in.Path)) || strings.Contains(in.Path, `\`)) {
			return nil, fmt.Errorf("bundle input %s has a path that is not relative: %q", in.Name, in.Path)
		}
		if got := digest([]byte(in.Data)); got != in.SHA256 {
			return nil, fmt.Errorf("bundle input %s does not match its hash: recorded %s, contents %s", in.Name, in.SHA256, got)
		}
	}
	return &b, nil
}

// Input returns the data of the named input.
func (b *Bundle) Input(name string) ([]byte, error) {
	for _, in := range b.Inputs {
		if in.Name == name {
			return []byte(in.Data), nil
		}
	}
	return nil, fmt.Errorf("bundle has no input %q", name)
}

// Reproduction compares a replay with its bundle.
type Reproduction struct {
	Reproduced  bool     `json:"reproduced"`
	Differences []string `json:"differences,omitempty"`
	// Build lists where this build differs from the exported one. It
	// explains a difference but does not decide the result.
	Build    []string `json:"build_differences,omitempty"`
	Expected Case     `json:"expected"`
	Actual   Case     `json:"actual"`
}

// Replay runs the bundle's scenario through s, as [Suite.RunData] does,
// and compares the first mismatch field by field. The case is redacted as
// on export, so paths below either module root compare equal. root is
// this checkout's module root. The error is non-nil only for an invalid
// request or cancellation.
func Replay[S any](ctx context.Context, b *Bundle, s Suite[S], root string) (Reproduction, error) {
	c, _, err := s.RunData(ctx, b.Mismatch.Name, []byte(b.Scenario.Data))
	if err != nil {
		return Reproduction{}, err
	}
	want, got := b.Mismatch, redactCase(newRedactor(root), c)
	r := Reproduction{Expected: want, Actual: got}
	for _, d := range []struct{ field, want, got string }{
		{"scenario_hash", want.ScenarioHash, got.ScenarioHash},
		{"seed", fmt.Sprint(want.Seed), fmt.Sprint(got.Seed)},
		{"step", fmt.Sprint(want.Step), fmt.Sprint(got.Step)},
		{"action", want.Action, got.Action},
		{"tick", fmt.Sprint(want.Tick), fmt.Sprint(got.Tick)},
		{"hash", want.Hash, got.Hash},
		{"predicate", want.Predicate, got.Predicate},
		{"previous_actions", want.Previous, got.Previous},
		{"failure", want.Failure, got.Failure},
	} {
		if d.want != d.got {
			r.Differences = append(r.Differences, fmt.Sprintf("%s: bundle %q, replay %q", d.field, d.want, d.got))
		}
	}
	r.Reproduced = len(r.Differences) == 0
	here := CurrentBuild(root)
	if here.Revision != b.Build.Revision || here.Modified != b.Build.Modified {
		r.Build = append(r.Build, fmt.Sprintf("revision: bundle %s, replay %s", b.Build.Label(), here.Label()))
	}
	if here.Go != b.Build.Go {
		r.Build = append(r.Build, fmt.Sprintf("go: bundle %s, replay %s", b.Build.Go, here.Go))
	}
	paths := maps.Clone(b.Build.Modules)
	if paths == nil {
		paths = map[string]string{}
	}
	maps.Copy(paths, here.Modules)
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if w, g := b.Build.Modules[path], here.Modules[path]; w != g {
			r.Build = append(r.Build, fmt.Sprintf("%s: bundle %s, replay %s", path, orNone(w), orNone(g)))
		}
	}
	return r, nil
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
