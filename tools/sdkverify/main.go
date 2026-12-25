// Command sdkverify checks a candidate SDK update on two independent
// consumers before anyone moves their pins: Waterworks and the lamps
// example of Playtest. It only reports; it never writes to the SDK or to a
// consumer's checkout.
//
// The update is the candidate SDK's go.mod (-to): its requirements are
// the pins, its replace lines the forks. With -from, the previous SDK
// go.mod, only what differs between the two is applied. Each may be a
// file or a Git object of the SDK repository, like v0.1.0-alpha.12:go.mod.
// -version also pins the SDK module itself.
//
// For each consumer it copies the revision -ref of its checkout with git
// archive into a temporary directory. The lamps example becomes a module
// of its own that requires Playtest at the version of that revision. Then,
// with GOWORK=off and CGO_ENABLED=0, it:
//
//  1. baseline: builds ./..., reads the module graph, checks it against
//     the candidate's pins and forks, and runs the reference routes;
//  2. update: sets the pins and forks of modules in the consumer's graph
//     with go mod edit, runs go mod tidy and repeats step 1;
//  3. revert: restores the original go.mod and go.sum and repeats step 1.
//
// A route's result is its exit status and the SHA-256 of its standard
// output. The reference routes are the Waterworks scenario suite
// (cmd/playtest) and the lamps scenarios (cmd/lamps-playtest).
//
// A consumer passes when every phase builds, no intended fork is missing
// or wrong after the update, the update leaves every route result
// unchanged, and the revert restores the baseline module graph and route
// results. The report holds no temporary paths or timings, so the same
// inputs give the same report.
//
//	go run ./tools/sdkverify -from v0.1.0-alpha.11:go.mod -to v0.1.0-alpha.12:go.mod
//	go run ./tools/sdkverify -to go.mod -version v0.1.0-alpha.12 -json
//
// The exit status is 0 when both consumers pass, 1 when one does not and
// 2 when the tool cannot run.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// report is the tool's output.
type report struct {
	Update    *update          `json:"update"`
	Consumers []consumerReport `json:"consumers"`
	OK        bool             `json:"ok"`
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sdkverify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	to := fs.String("to", "go.mod", "candidate SDK go.mod: a file, or a Git object like v0.1.0-alpha.12:go.mod")
	from := fs.String("from", "", "previous SDK go.mod; when set, only the pins and forks that differ are applied")
	sdkVersion := fs.String("version", "", "also pin the SDK module itself at this version")
	waterworks := fs.String("waterworks", "", "Waterworks checkout (default ../waterworks beside the SDK)")
	playtest := fs.String("playtest", "", "Playtest checkout (default ../playtest beside the SDK)")
	ref := fs.String("ref", "origin/main", "revision of each consumer to copy")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	keep := fs.Bool("keep", false, "keep the temporary copies and print their path on standard error")
	timeout := fs.Duration("timeout", 15*time.Minute, "limit for each route run")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "sdkverify: unexpected arguments:", fs.Args())
		return 2
	}

	r := &runner{}
	top := ""
	if out, err := r.output(ctx, "", "git", "rev-parse", "--show-toplevel"); err == nil {
		top = strings.TrimSpace(out)
	}
	sibling := func(flagValue, name string) string {
		if flagValue != "" || top == "" {
			return flagValue
		}
		return filepath.Join(filepath.Dir(top), name)
	}
	consumers := defaultConsumers(sibling(*waterworks, "waterworks"), sibling(*playtest, "playtest"), *ref)

	tmp, err := os.MkdirTemp("", "trogon-sdkverify-")
	if err != nil {
		fmt.Fprintln(stderr, "sdkverify:", err)
		return 2
	}
	if *keep {
		fmt.Fprintln(stderr, "sdkverify: copies kept in", tmp)
	} else {
		defer os.RemoveAll(tmp)
	}

	if !filepath.IsAbs(*to) && top != "" && *to == "go.mod" {
		*to = filepath.Join(top, "go.mod")
	}
	rep, err := verify(ctx, r, tmp, top, *from, *to, *sdkVersion, *timeout, consumers)
	if err != nil {
		fmt.Fprintln(stderr, "sdkverify:", err)
		return 2
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintln(stderr, "sdkverify:", err)
			return 2
		}
	} else {
		writeText(stdout, rep)
	}
	if !rep.OK {
		return 1
	}
	return 0
}

// defaultConsumers are the two independent consumers of NEXT-05.
func defaultConsumers(waterworks, playtest, ref string) []consumer {
	return []consumer{
		{
			Name: "waterworks", Repo: waterworks, Ref: ref,
			Routes: []route{{Name: "scenarios", Package: "./cmd/playtest"}},
		},
		{
			Name: "lamps", Repo: playtest, Ref: ref, Path: "example/lamps",
			Module: "lamps", Parent: "github.com/trogonengine/trogon/playtest",
			Routes: []route{{Name: "scenarios", Package: "./cmd/lamps-playtest", Dir: "testdata"}},
		},
	}
}

// verify reads the update and checks it on every consumer.
func verify(ctx context.Context, r *runner, tmp, top, from, to, sdkVersion string, timeout time.Duration, consumers []consumer) (*report, error) {
	v := &verifier{r: r, tmp: tmp, routeTimeout: timeout}
	toMod, err := loadModFile(ctx, r, top, to, tmp)
	if err != nil {
		return nil, err
	}
	var fromMod *modFile
	if from != "" {
		if fromMod, err = loadModFile(ctx, r, top, from, tmp); err != nil {
			return nil, err
		}
	}
	u := newUpdate(fromMod, toMod, sdkVersion)
	u.From, u.To = v.name(from), v.name(to)
	rep := &report{Update: u, OK: true}
	for _, c := range consumers {
		cr := v.verifyConsumer(ctx, c, u)
		rep.OK = rep.OK && cr.Error == "" && cr.Verdict.ok()
		rep.Consumers = append(rep.Consumers, cr)
	}
	return rep, nil
}

// verifier holds what every consumer run shares.
type verifier struct {
	r            *runner
	tmp          string
	routeTimeout time.Duration
}

// name returns a go.mod source as the report shows it: a Git object as
// given, a file by its base name.
func (v *verifier) name(src string) string {
	if _, err := os.Stat(src); err == nil {
		return filepath.Base(filepath.Dir(src)) + "/" + filepath.Base(src)
	}
	return src
}

// clean returns the first lines of an error without the temporary
// directory, so reports do not depend on where the copies were made.
func (v *verifier) clean(err error) string {
	s := strings.ReplaceAll(strings.TrimSpace(err.Error()), v.tmp, "$WORK")
	lines := strings.Split(s, "\n")
	if len(lines) > 20 {
		lines = append(lines[:20], "...")
	}
	return strings.Join(lines, "\n")
}

// runner runs commands with the workspace and cgo off.
type runner struct{}

func (*runner) environ() []string {
	return append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
}

// output runs a command and returns its standard output. On failure the
// error holds the command and its standard error.
func (r *runner) output(ctx context.Context, dir, prog string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, prog, args...)
	cmd.Dir = dir
	cmd.Env = r.environ()
	if prog == "git" {
		// Reading a consumer must not opportunistically refresh its index.
		cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%s %s: %v\n%s", prog, strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String(), nil
}

// writeText prints the report for a reader: per consumer, what the update
// changed and how each phase differs from the intended pins and forks.
func writeText(w io.Writer, rep *report) {
	u := rep.Update
	if u.From != "" {
		fmt.Fprintf(w, "update %s -> %s: %d pins, %d forks, %d dropped forks\n", u.From, u.To, len(u.Pins), len(u.Forks), len(u.Drop))
	} else {
		fmt.Fprintf(w, "update to %s: %d pins, %d forks\n", u.To, len(u.Pins), len(u.Forks))
	}
	for _, c := range rep.Consumers {
		fmt.Fprintf(w, "\n%s (%s)\n", c.Name, c.Source)
		if c.Error != "" {
			fmt.Fprintf(w, "  ERROR %s\n", indent(c.Error))
			continue
		}
		if len(c.Applied) == 0 {
			fmt.Fprintln(w, "  applied nothing: the consumer already has the update, or uses none of its modules")
		}
		for _, a := range c.Applied {
			fmt.Fprintln(w, "  applied", a)
		}
		for _, p := range c.Phases {
			fmt.Fprintf(w, "  %-8s build %s, %d modules %s\n", p.Name, firstLine(p.Build), p.Graph.Modules, short(p.Graph.Hash))
			if p.Edit != "" {
				fmt.Fprintf(w, "           edit failed: %s\n", indent(p.Edit))
			}
			for _, m := range p.Graph.Moved {
				fmt.Fprintln(w, "           moved", m)
			}
			// The revert repeats the baseline: give its counts only.
			details := p.Name != "revert"
			counts := map[string]int{}
			for _, f := range p.Forks {
				counts[f.Status]++
				if details && (f.Status == forkMissing || f.Status == forkWrong || f.Status == forkExtra) {
					fmt.Fprintf(w, "           fork %s %s: %s (built from %s, intended %s)\n", f.Module, f.Selected, f.Status, orUpstream(f.Actual), orNone(f.Intended))
				}
			}
			fmt.Fprintf(w, "           forks: %d ok, %d missing, %d wrong, %d unused, %d extra\n",
				counts[forkOK], counts[forkMissing], counts[forkWrong], counts[forkUnused], counts[forkExtra])
			differ := 0
			for _, pc := range p.Pins {
				if pc.Status != "ok" {
					differ++
					if details {
						fmt.Fprintf(w, "           pin %s: %s, intended %s\n", pc.Module, pc.Actual, pc.Intended)
					}
				}
			}
			fmt.Fprintf(w, "           pins: %d as intended, %d differ\n", len(p.Pins)-differ, differ)
			for _, rt := range p.Routes {
				if rt.Build != "" {
					fmt.Fprintf(w, "           route %s: build failed: %s\n", rt.Name, indent(rt.Build))
					continue
				}
				change := ", same as baseline"
				if p.Name == "baseline" {
					change = ""
				} else if rt.Change != "" {
					change = ", CHANGED: " + rt.Change
				}
				fmt.Fprintf(w, "           route %s: exit %d, %d lines %s%s\n", rt.Name, rt.Exit, rt.Lines, short(rt.Hash), change)
			}
		}
		vd := c.Verdict
		fmt.Fprintf(w, "  verdict: builds %s, forks %s, routes %s, revert %s\n",
			yes(vd.Builds, "ok", "FAIL"), yes(vd.Forks, "ok", "FAIL"),
			yes(vd.Unchanged, "unchanged", "CHANGED"), yes(vd.Restored, "restores the baseline", "DIFFERS"))
	}
	fmt.Fprintf(w, "\nsdkverify: %s\n", yes(rep.OK, "ok", "FAIL"))
}

func short(hash string) string {
	if len(hash) > len("sha256:")+12 {
		return hash[:len("sha256:")+12]
	}
	return hash
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

func indent(s string) string { return strings.ReplaceAll(s, "\n", "\n             ") }

func orUpstream(s string) string {
	if s == "" {
		return "upstream"
	}
	return s
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func yes(b bool, t, f string) string {
	if b {
		return t
	}
	return f
}
