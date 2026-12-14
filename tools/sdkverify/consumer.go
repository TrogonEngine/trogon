package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// consumer is a project that depends on the SDK's modules. The tool works
// on a copy and never writes to Repo.
type consumer struct {
	Name string
	Repo string // the consumer's checkout
	Ref  string // Git revision to copy with git archive; "" copies the files on disk
	Path string // subdirectory of Repo to copy; "" for all of it

	// Module, when set, makes the copied subdirectory a module of its own
	// with this path that requires Parent, the module of Repo, at
	// ParentVersion (or, when that is "", at the version of Ref). Imports
	// of Parent/Path are rewritten to Module.
	Module, Parent, ParentVersion string

	Routes []route
}

// route is a reference route: a command of the consumer whose standard
// output and exit status are its result.
type route struct {
	Name    string
	Package string   // relative to the module root, like ./cmd/playtest
	Tags    string   // build tags
	Dir     string   // working directory relative to the module root
	Args    []string // command-line arguments
}

// prepare copies c into dir and returns a description of the source.
func (v *verifier) prepare(ctx context.Context, c consumer, dir string) (string, error) {
	source := "working tree"
	if c.Ref == "" {
		if err := copyDir(filepath.Join(c.Repo, filepath.FromSlash(c.Path)), dir); err != nil {
			return "", err
		}
	} else {
		commit, err := v.r.output(ctx, c.Repo, "git", "rev-parse", "--short=12", c.Ref+"^{commit}")
		if err != nil {
			return "", err
		}
		source = c.Ref + " " + strings.TrimSpace(commit)
		if err := v.archive(ctx, c.Repo, c.Ref, c.Path, dir); err != nil {
			return "", err
		}
	}
	if c.Path != "" {
		source += ", " + c.Path
	}
	if c.Module == "" {
		return source, nil
	}
	parentVersion := c.ParentVersion
	if parentVersion == "" && c.Ref == "" {
		return "", fmt.Errorf("%s: a copy of the working tree needs the version of %s", c.Name, c.Parent)
	}
	if parentVersion == "" {
		var err error
		if parentVersion, err = v.refVersion(ctx, c); err != nil {
			return "", err
		}
	}
	if err := rewriteImports(dir, c.Parent+"/"+c.Path, c.Module); err != nil {
		return "", err
	}
	for _, args := range [][]string{
		{"mod", "init", c.Module},
		{"mod", "edit", "-require=" + c.Parent + "@" + parentVersion},
		{"mod", "tidy"},
	} {
		if _, err := v.r.output(ctx, dir, "go", args...); err != nil {
			return "", err
		}
	}
	return source + " as " + c.Module + " requiring " + c.Parent + " " + parentVersion, nil
}

// refVersion returns the module version of c.Ref: its tag when one points
// at it, otherwise the version the go command resolves for the commit.
func (v *verifier) refVersion(ctx context.Context, c consumer) (string, error) {
	if tag, err := v.r.output(ctx, c.Repo, "git", "describe", "--tags", "--exact-match", c.Ref); err == nil && strings.HasPrefix(tag, "v") {
		return strings.TrimSpace(tag), nil
	}
	commit, err := v.r.output(ctx, c.Repo, "git", "rev-parse", c.Ref+"^{commit}")
	if err != nil {
		return "", err
	}
	out, err := v.r.output(ctx, v.tmp, "go", "list", "-m", "-f", "{{.Version}}", c.Parent+"@"+strings.TrimSpace(commit))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// archive extracts path at ref of the repository into dir with git
// archive, which reads the object store and leaves the checkout alone.
func (v *verifier) archive(ctx context.Context, repo, ref, path, dir string) error {
	args := []string{"archive", "--format=tar", ref}
	if path != "" {
		args = append(args, "--", path)
	}
	out, err := v.r.output(ctx, repo, "git", args...)
	if err != nil {
		return err
	}
	prefix := ""
	if path != "" {
		prefix = strings.TrimSuffix(path, "/") + "/"
	}
	tr := tar.NewReader(strings.NewReader(out))
	n := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(h.Name, prefix)
		if !ok || name == "" || h.Typeflag != tar.TypeReg {
			continue
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		if !strings.HasPrefix(to, filepath.Clean(dir)+string(filepath.Separator)) {
			return fmt.Errorf("git archive: %s leaves the copy", h.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := writeFile(to, data, fs.FileMode(h.Mode)&0o755|0o644); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return fmt.Errorf("git archive %s %s: no files", ref, path)
	}
	return nil
}

// copyDir copies the regular files under src into dst, leaving out .git.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(dst, rel), data, info.Mode().Perm()|0o600)
	})
}

func writeFile(name string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	return os.WriteFile(name, data, mode)
}

// rewriteImports replaces the import path from, and its subpackages, with
// to in every Go file under dir.
func rewriteImports(dir, from, to string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := bytes.ReplaceAll(data, []byte(`"`+from+`"`), []byte(`"`+to+`"`))
		out = bytes.ReplaceAll(out, []byte(`"`+from+`/`), []byte(`"`+to+`/`))
		if bytes.Equal(out, data) {
			return nil
		}
		return os.WriteFile(p, out, 0o644)
	})
}

// module is one entry of `go list -m -json all`.
type module struct {
	Path, Version string
	Main          bool
	Replace       *version
}

func (m module) line() string {
	s := strings.TrimSpace(m.Path + " " + m.Version)
	if m.Replace != nil {
		s += " => " + m.Replace.String()
	}
	return s
}

// readGraph returns the consumer's resolved module graph.
func (v *verifier) readGraph(ctx context.Context, dir string) ([]module, error) {
	out, err := v.r.output(ctx, dir, "go", "list", "-mod=readonly", "-m", "-json", "all")
	if err != nil {
		return nil, err
	}
	var mods []module
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		var m module
		if err := dec.Decode(&m); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		mods = append(mods, m)
	}
	return mods, nil
}

// graphSummary is the module graph of one phase.
type graphSummary struct {
	Modules int      `json:"modules"`
	Hash    string   `json:"hash"`
	Moved   []string `json:"moved,omitempty"` // modules that differ from the baseline
	lines   []string
}

func summarize(mods []module, base *graphSummary) graphSummary {
	g := graphSummary{Modules: len(mods)}
	for _, m := range mods {
		g.lines = append(g.lines, m.line())
	}
	g.Hash = digest([]byte(strings.Join(g.lines, "\n")))
	if base != nil {
		g.Moved = moved(base.lines, g.lines)
	}
	return g
}

// moved returns how each module differs between two graphs, by path.
func moved(before, after []string) []string {
	key := func(line string) string { return strings.Fields(line)[0] }
	old := map[string]string{}
	for _, l := range before {
		old[key(l)] = l
	}
	seen := map[string]bool{}
	var out []string
	for _, l := range after {
		k := key(l)
		seen[k] = true
		switch o, ok := old[k]; {
		case !ok:
			out = append(out, "+ "+l)
		case o != l:
			out = append(out, o+" -> "+strings.TrimSpace(strings.TrimPrefix(l, k)))
		}
	}
	for _, l := range before {
		if !seen[key(l)] {
			out = append(out, "- "+l)
		}
	}
	return out
}

// Fork statuses. A missing or wrong fork fails the update; an unused one
// is a fork of a module outside the consumer's graph.
const (
	forkOK      = "ok"
	forkMissing = "missing" // the module is built from upstream
	forkWrong   = "wrong"   // replaced by something other than the intended fork
	forkUnused  = "unused"
	forkExtra   = "extra" // a replacement the SDK does not make
)

// forkCheck compares one fork the SDK intends with the consumer's graph.
type forkCheck struct {
	Module   string `json:"module"`
	Selected string `json:"selected,omitempty"` // version the graph selects
	Intended string `json:"intended,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Status   string `json:"status"`
}

// checkForks reports, for every intended fork, whether the consumer's
// graph builds the module from it, and lists the graph's other
// replacements.
func checkForks(mods []module, intended []fork) []forkCheck {
	byPath := map[string]module{}
	for _, m := range mods {
		byPath[m.Path] = m
	}
	var out []forkCheck
	known := map[string]bool{}
	for _, f := range intended {
		known[f.Old.Path] = true
		c := forkCheck{Module: f.Old.Path, Intended: f.New.String()}
		m, ok := byPath[f.Old.Path]
		switch {
		case !ok:
			c.Status = forkUnused
		case m.Replace == nil:
			c.Selected, c.Status = m.Version, forkMissing
		default:
			c.Selected, c.Actual = m.Version, m.Replace.String()
			c.Status = forkWrong
			if *m.Replace == f.New {
				c.Status = forkOK
			}
		}
		out = append(out, c)
	}
	for _, m := range mods {
		if m.Replace != nil && !known[m.Path] {
			out = append(out, forkCheck{Module: m.Path, Selected: m.Version, Actual: m.Replace.String(), Status: forkExtra})
		}
	}
	return out
}

// pinCheck compares one pin the SDK intends with the version the
// consumer's graph selects.
type pinCheck struct {
	Module   string `json:"module"`
	Intended string `json:"intended"`
	Actual   string `json:"actual"`
	Status   string `json:"status"` // ok or differs
}

func checkPins(mods []module, intended []version) []pinCheck {
	byPath := map[string]module{}
	for _, m := range mods {
		byPath[m.Path] = m
	}
	var out []pinCheck
	for _, p := range intended {
		m, ok := byPath[p.Path]
		if !ok || m.Main {
			continue
		}
		c := pinCheck{Module: p.Path, Intended: p.Version, Actual: m.Version, Status: "ok"}
		if m.Version != p.Version {
			c.Status = "differs"
		}
		out = append(out, c)
	}
	return out
}

// routeResult is the result of one reference route. Two runs agree when
// Build, Exit and Hash are equal.
type routeResult struct {
	Name   string `json:"name"`
	Build  string `json:"build,omitempty"` // the build error, if any
	Exit   int    `json:"exit"`
	Lines  int    `json:"lines"`
	Hash   string `json:"hash,omitempty"`   // of standard output
	Change string `json:"change,omitempty"` // how it differs from the baseline
	stdout []string
}

func (r routeResult) same(o routeResult) bool {
	return (r.Build == "") == (o.Build == "") && r.Exit == o.Exit && r.Hash == o.Hash
}

// compareRoute describes how r differs from base, or returns "".
func compareRoute(base, r routeResult) string {
	switch {
	case r.same(base):
		return ""
	case (r.Build == "") != (base.Build == ""):
		if r.Build == "" {
			return "builds now"
		}
		return "does not build"
	case r.Exit != base.Exit:
		return fmt.Sprintf("exit %d, was %d", r.Exit, base.Exit)
	}
	for i := range max(len(r.stdout), len(base.stdout)) {
		var a, b string
		if i < len(base.stdout) {
			a = base.stdout[i]
		}
		if i < len(r.stdout) {
			b = r.stdout[i]
		}
		if a != b {
			return fmt.Sprintf("line %d: %q, was %q", i+1, clip(b), clip(a))
		}
	}
	return "output differs"
}

func clip(s string) string {
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

// runRoute builds and runs one route in the copy at dir.
func (v *verifier) runRoute(ctx context.Context, dir, bin string, rt route) routeResult {
	res := routeResult{Name: rt.Name}
	args := []string{"build", "-mod=readonly", "-buildvcs=false", "-o", bin}
	if rt.Tags != "" {
		args = append(args, "-tags", rt.Tags)
	}
	if _, err := v.r.output(ctx, dir, "go", append(args, rt.Package)...); err != nil {
		res.Build = v.clean(err)
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, v.routeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, rt.Args...)
	cmd.Dir = filepath.Join(dir, filepath.FromSlash(rt.Dir))
	cmd.Env = v.r.environ()
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		res.Exit = exit.ExitCode()
	case err != nil:
		res.Build = v.clean(err)
		return res
	}
	res.Hash = digest(stdout.Bytes())
	res.stdout = strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	if stdout.Len() == 0 {
		res.stdout = nil
	}
	res.Lines = len(res.stdout)
	return res
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// phase is one pass over a consumer: baseline, update or revert.
type phase struct {
	Name   string        `json:"name"`
	Edit   string        `json:"edit,omitempty"` // error applying the pins
	Build  string        `json:"build"`          // ok, or the error of go build ./...
	Graph  graphSummary  `json:"graph"`
	Pins   []pinCheck    `json:"pins,omitempty"`
	Forks  []forkCheck   `json:"forks,omitempty"`
	Routes []routeResult `json:"routes"`
}

func (p *phase) built() bool {
	if p.Edit != "" || p.Build != "ok" {
		return false
	}
	for _, r := range p.Routes {
		if r.Build != "" {
			return false
		}
	}
	return true
}

// runPhase builds the copy at dir with the workspace off, reads its
// module graph against the update's intended pins and forks, and runs the
// routes. base is the baseline phase, or nil for the baseline itself.
func (v *verifier) runPhase(ctx context.Context, c consumer, dir, name string, u *update, base *phase) phase {
	p := phase{Name: name, Build: "ok"}
	if _, err := v.r.output(ctx, dir, "go", "build", "-mod=readonly", "-buildvcs=false", "./..."); err != nil {
		p.Build = v.clean(err)
	}
	mods, err := v.readGraph(ctx, dir)
	if err != nil {
		p.Build = v.clean(err)
	}
	var baseGraph *graphSummary
	if base != nil {
		baseGraph = &base.Graph
	}
	p.Graph = summarize(mods, baseGraph)
	p.Pins = checkPins(mods, u.IntendedPins)
	p.Forks = checkForks(mods, u.IntendedForks)
	bin := filepath.Join(v.tmp, "bin", c.Name)
	for _, rt := range c.Routes {
		r := v.runRoute(ctx, dir, filepath.Join(bin, rt.Name), rt)
		if base != nil {
			for _, b := range base.Routes {
				if b.Name == r.Name {
					r.Change = compareRoute(b, r)
				}
			}
		}
		p.Routes = append(p.Routes, r)
	}
	return p
}

// verdict sums up one consumer.
type verdict struct {
	Builds    bool `json:"builds"`    // every phase and route builds with the workspace off
	Forks     bool `json:"forks"`     // after the update, no intended fork is missing or wrong
	Unchanged bool `json:"unchanged"` // the update leaves every route result as it was
	Restored  bool `json:"restored"`  // reverting gives the baseline graph and route results
}

func (v verdict) ok() bool { return v.Builds && v.Forks && v.Unchanged && v.Restored }

// consumerReport is the result for one consumer.
type consumerReport struct {
	Name    string   `json:"name"`
	Source  string   `json:"source,omitempty"`
	Error   string   `json:"error,omitempty"` // the copy could not be made
	Applied []string `json:"applied"`
	Phases  []phase  `json:"phases,omitempty"`
	Verdict verdict  `json:"verdict"`
}

// verifyConsumer copies c, runs the baseline, applies u and runs again,
// then restores the copy's original go.mod and go.sum and runs a third
// time.
func (v *verifier) verifyConsumer(ctx context.Context, c consumer, u *update) consumerReport {
	rep := consumerReport{Name: c.Name, Applied: []string{}}
	dir := filepath.Join(v.tmp, "consumers", c.Name)
	source, err := v.prepare(ctx, c, dir)
	if err != nil {
		rep.Error = v.clean(err)
		return rep
	}
	rep.Source = source
	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		rep.Error = v.clean(err)
		return rep
	}
	gosum, sumErr := os.ReadFile(filepath.Join(dir, "go.sum"))

	base := v.runPhase(ctx, c, dir, "baseline", u, nil)

	m, err := readModFile(ctx, v.r, filepath.Join(dir, "go.mod"))
	if err == nil {
		graph := map[string]module{}
		mods, _ := v.readGraph(ctx, dir)
		for _, mod := range mods {
			graph[mod.Path] = mod
		}
		var args []string
		args, rep.Applied = u.editArgs(m, graph)
		if rep.Applied == nil {
			rep.Applied = []string{}
		}
		if len(args) > 0 {
			if _, err = v.r.output(ctx, dir, "go", append([]string{"mod", "edit"}, args...)...); err == nil {
				_, err = v.r.output(ctx, dir, "go", "mod", "tidy")
			}
		}
	}
	upd := v.runPhase(ctx, c, dir, "update", u, &base)
	if err != nil {
		upd.Edit = v.clean(err)
	}

	err = os.WriteFile(filepath.Join(dir, "go.mod"), gomod, 0o644)
	if err == nil && sumErr == nil {
		err = os.WriteFile(filepath.Join(dir, "go.sum"), gosum, 0o644)
	} else if err == nil {
		err = os.Remove(filepath.Join(dir, "go.sum"))
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	rev := v.runPhase(ctx, c, dir, "revert", u, &base)
	if err != nil {
		rev.Edit = v.clean(err)
	}
	rep.Phases = []phase{base, upd, rev}

	rep.Verdict = verdict{
		Builds:    base.built() && upd.built() && rev.built(),
		Forks:     !slices.ContainsFunc(upd.Forks, func(f forkCheck) bool { return f.Status == forkMissing || f.Status == forkWrong }),
		Unchanged: !slices.ContainsFunc(upd.Routes, func(r routeResult) bool { return r.Change != "" }),
		Restored: rev.Edit == "" && (rev.Build == "ok") == (base.Build == "ok") && rev.Graph.Hash == base.Graph.Hash &&
			!slices.ContainsFunc(rev.Routes, func(r routeResult) bool { return r.Change != "" }),
	}
	return rep
}
