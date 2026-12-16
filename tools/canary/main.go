// Command canary is the weekly dependency and Go release-candidate canary
// (docs/blueprint/01-vision-scope-constraints.md, "Dependency Policy",
// item 3). It only reports: a failure blocks nothing, and moving go.mod
// stays a reviewed change of its own.
//
// It copies the working tree (the files git tracks, and untracked files it
// does not ignore) into a temporary directory and works there, so the
// repository is never changed:
//
//  1. moves the dependencies: with -at release, every module to its newest
//     release (go get -u ./...); with -at commit, every direct requirement
//     to the newest commit of its repository; with -at none, nowhere;
//  2. runs go mod tidy and reports each version it moved;
//  3. says whether each patch in tools/forks/wgpu is still needed;
//  4. builds the seven cross-build targets with CGO_ENABLED=0, then runs
//     go vet and go test (skipped with -test=false).
//
// With -go it runs every step with that toolchain through GOTOOLCHAIN, for
// example -go go1.28rc1.
//
// Run it by hand from anywhere in the repository.
//
//	go run ./tools/canary                      # newest releases
//	go run ./tools/canary -at commit           # newest commits
//	go run ./tools/canary -at none -go go1.28rc1
//
// The exit status is 0 whatever the steps report; it is 2 only when the
// canary itself cannot run.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// targets are the cross-build targets, as in the engine's arch tests.
var targets = []string{
	"linux/amd64", "linux/arm64",
	"windows/amd64", "windows/arm64",
	"darwin/amd64", "darwin/arm64",
	"js/wasm",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("canary", flag.ContinueOnError)
	fs.SetOutput(stderr)
	at := fs.String("at", "release", "move dependencies to their newest: release, commit or none")
	toolchain := fs.String("go", "", "Go toolchain to use, as GOTOOLCHAIN (for example go1.28rc1)")
	test := fs.Bool("test", true, "run go vet and go test after the builds")
	keep := fs.Bool("keep", false, "keep the temporary copy and print its path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *at != "release" && *at != "commit" && *at != "none" {
		fmt.Fprintf(stderr, "canary: -at %q: want release, commit or none\n", *at)
		return 2
	}

	top, err := output("", nil, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(stderr, "canary:", err)
		return 2
	}
	work, err := os.MkdirTemp("", "god3-canary-")
	if err != nil {
		fmt.Fprintln(stderr, "canary:", err)
		return 2
	}
	if *keep {
		fmt.Fprintln(stdout, "copy kept in", work)
	} else {
		defer os.RemoveAll(work)
	}
	if err := copyTree(strings.TrimSpace(top), work); err != nil {
		fmt.Fprintln(stderr, "canary:", err)
		return 2
	}

	env := []string{"CGO_ENABLED=0"}
	if *toolchain != "" {
		env = append(env, "GOTOOLCHAIN="+*toolchain)
	}
	r := &report{w: stdout}
	r.step("go version", work, env, "go", "version")

	before, _ := output(work, env, "go", "list", "-m", "all")
	switch *at {
	case "release":
		r.step("go get -u ./...", work, env, "go", "get", "-u", "./...")
	case "commit":
		mods, err := output(work, env, "go", "list", "-m", "-f", "{{if not .Indirect}}{{if not .Main}}{{.Path}}{{end}}{{end}}", "all")
		if err != nil {
			r.fail("list direct requirements", err.Error())
			break
		}
		for _, mod := range strings.Fields(mods) {
			url := repoURL(mod)
			head, err := output(work, nil, "git", "ls-remote", url, "HEAD")
			if err != nil || len(strings.Fields(head)) == 0 {
				r.fail("newest commit of "+mod, fmt.Sprint("git ls-remote ", url, ": ", err))
				continue
			}
			r.step("go get "+mod+"@HEAD", work, env, "go", "get", mod+"@"+strings.Fields(head)[0])
		}
	}
	r.step("go mod tidy", work, env, "go", "mod", "tidy")
	after, _ := output(work, env, "go", "list", "-m", "all")
	for _, line := range moved(before, after) {
		fmt.Fprintln(stdout, "  moved", line)
	}

	r.checkGPUPatches(work, env)

	for _, t := range targets {
		goos, goarch, _ := strings.Cut(t, "/")
		r.step("build "+t, work, append(env, "GOOS="+goos, "GOARCH="+goarch), "go", "build", "./...")
	}
	if *test {
		r.step("go vet ./...", work, env, "go", "vet", "./...")
		r.step("go test ./...", work, env, "go", "test", "./...")
	}
	fmt.Fprintf(stdout, "canary: %d of %d steps failed (report only)\n", r.failed, r.steps)
	return 0
}

// report prints one line per step and the first lines of a failure.
type report struct {
	w             io.Writer
	steps, failed int
}

func (r *report) step(name, dir string, env []string, prog string, args ...string) {
	start := time.Now()
	out, err := output(dir, env, prog, args...)
	r.steps++
	if err != nil {
		r.failed++
		fmt.Fprintf(r.w, "FAIL  %s (%v)\n", name, time.Since(start).Round(time.Second))
		fmt.Fprintln(r.w, indent(head(err.Error(), 40)))
		return
	}
	fmt.Fprintf(r.w, "ok    %s (%v)\n", name, time.Since(start).Round(time.Second))
	if prog == "go" && len(args) > 0 && args[0] == "version" || prog == "bash" {
		fmt.Fprintln(r.w, indent(strings.TrimSpace(out)))
	}
}

func (r *report) fail(name, msg string) {
	r.steps++
	r.failed++
	fmt.Fprintf(r.w, "FAIL  %s\n%s\n", name, indent(msg))
}

// output runs a command and returns its standard output. On failure the
// error holds the command's combined output.
func output(dir string, env []string, prog string, args ...string) (string, error) {
	cmd := exec.Command(prog, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%s %s: %v\n%s%s", prog, strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String(), nil
}

// copyTree copies the files git tracks under top, and the untracked files
// it does not ignore, into dst as they are in the working tree.
func copyTree(top, dst string) error {
	list, err := output(top, nil, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	n := 0
	for name := range strings.SplitSeq(list, "\x00") {
		if name == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(top, name))
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted in the working tree
		} else if err != nil {
			return err
		}
		to := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return errors.New("git tracks no files here")
	}
	return nil
}

// repoURL returns the repository URL of a module on a code host whose
// repositories are the first three path elements, like github.com.
func repoURL(mod string) string {
	parts := strings.Split(mod, "/")
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return "https://" + strings.Join(parts, "/")
}

// moved returns "path old -> new" for every module whose version differs
// between two `go list -m all` outputs, and for added modules.
func moved(before, after string) []string {
	old := map[string]string{}
	for line := range strings.Lines(before) {
		if f := strings.Fields(line); len(f) >= 2 {
			old[f[0]] = f[1]
		}
	}
	var out []string
	for line := range strings.Lines(after) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch v, ok := old[f[0]]; {
		case !ok:
			out = append(out, f[0]+" (none) -> "+f[1])
		case v != f[1]:
			out = append(out, f[0]+" "+v+" -> "+f[1])
		}
	}
	return out
}

func head(s string, lines int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > lines {
		ls = append(ls[:lines], "...")
	}
	return strings.Join(ls, "\n")
}

func indent(s string) string {
	return "      " + strings.ReplaceAll(s, "\n", "\n      ")
}

// checkGPUPatches uses the selected fork version. The patch directory still
// bears the upstream name, which no longer appears in the module graph.
func (r *report) checkGPUPatches(work string, env []string) {
	const gpu = "github.com/trogonengine/gpu"
	patches, err := filepath.Glob(filepath.Join(work, "tools/forks/wgpu/patches/*.patch"))
	if err != nil {
		r.fail("list GPU patches", err.Error())
		return
	}
	if len(patches) == 0 {
		return
	}
	version, err := output(work, env, "go", "list", "-m", "-f", "{{.Version}}", gpu)
	if err != nil {
		r.fail("resolve "+gpu, err.Error())
		return
	}
	version = strings.TrimSpace(version)
	if version == "" {
		r.fail("resolve "+gpu, "no version selected")
		return
	}
	r.step("fork patches still needed?", work, env, "bash",
		append([]string{"tools/forks/patchstatus.sh", gpu, version}, patches...)...)
}
