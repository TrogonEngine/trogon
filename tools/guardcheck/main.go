// Command guardcheck refuses agent commits that change guarded paths. The
// merge queue runs it under the owner's account, outside every agent
// worktree, before a branch enters main (docs/agent-guards.md; blueprint
// 10-agent-api.md, "Agent-written code", and 14-open-decisions.md, "Agent
// commits and guarded paths").
//
//	guardcheck [-C repo] base..head
//	guardcheck [-C repo] base head
//
// It reads every commit in base..head. A commit is an agent's when its
// author or committer email matches agent-*@*.invalid or its message has an
// Agent-Id: trailer; every other commit is the owner's. An agent commit
// that adds, changes, deletes or renames a path matched by the guard list
// (guarded-paths.txt, embedded in the binary) is refused unless a later
// owner commit in the range carries a trailer
//
//	Guarded-Approved-By: <commit>
//	Guarded-Approved-By: <path or guard pattern>
//
// naming the agent commit (its hash, 7 characters or more) or each guarded
// path it changed. A merge commit is checked for the paths it changes
// relative to all of its parents (git diff-tree --cc), so merging main into
// an agent branch does not count the owner's own changes.
//
// The exit status is 0 when nothing is refused, 1 when a guarded change
// lacks approval and 2 when the check cannot run. It stops accidents by
// cooperative agents; it is not a security boundary.
package main

import (
	"bytes"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strings"
)

//go:embed guarded-paths.txt
var guardList string

// The trailers guardcheck reads.
const (
	agentTrailer    = "Agent-Id"
	approvalTrailer = "Guarded-Approved-By"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("guardcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("C", ".", "the git repository to check")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: guardcheck [-C repo] base..head | base head")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rng, err := revRange(fs.Args())
	if err != nil {
		fmt.Fprintln(stderr, "guardcheck:", err)
		fs.Usage()
		return 2
	}
	patterns, err := parseGuards(guardList)
	if err != nil {
		fmt.Fprintln(stderr, "guardcheck: guarded-paths.txt:", err)
		return 2
	}
	commits, err := loadCommits(*dir, rng)
	if err != nil {
		fmt.Fprintln(stderr, "guardcheck:", err)
		return 2
	}
	refused, approved := check(commits, patterns)
	for _, line := range approved {
		fmt.Fprintln(stdout, "approved:", line)
	}
	for _, line := range refused {
		fmt.Fprintln(stderr, "refused:", line)
	}
	agents := 0
	for _, c := range commits {
		if c.agent() {
			agents++
		}
	}
	fmt.Fprintf(stdout, "guardcheck: %s: %d commits, %d by agents, %d guarded changes approved, %d refused\n",
		rng, len(commits), agents, len(approved), len(refused))
	if len(refused) > 0 {
		fmt.Fprintf(stderr, "guardcheck: an owner commit after them with a %s: trailer naming the commit or the path approves them\n", approvalTrailer)
		return 1
	}
	return 0
}

// revRange turns the arguments into one base..head range.
func revRange(args []string) (string, error) {
	var rng string
	switch len(args) {
	case 1:
		rng = args[0]
		if !strings.Contains(rng, "..") || strings.Contains(rng, "...") {
			return "", fmt.Errorf("%q is not a base..head range", rng)
		}
	case 2:
		rng = args[0] + ".." + args[1]
	default:
		return "", errors.New("want one base..head range or a base and a head")
	}
	base, head, _ := strings.Cut(rng, "..")
	if base == "" || head == "" || strings.HasPrefix(base, "-") {
		return "", fmt.Errorf("%q is not a base..head range", rng)
	}
	return rng, nil
}

// commit is one commit of the range, as guardcheck needs it.
type commit struct {
	hash      string
	author    string // author email
	committer string // committer email
	agentIDs  []string
	approvals []string
	paths     []string // paths changed; loaded for agent commits only
}

// agent reports whether an agent made or rewrote the commit.
func (c commit) agent() bool {
	return len(c.agentIDs) > 0 || agentEmail(c.author) || agentEmail(c.committer)
}

func (c commit) short() string {
	return c.hash[:min(len(c.hash), 12)]
}

// agentEmail reports whether email is an agent identity, agent-<id>@<host>.invalid.
func agentEmail(email string) bool {
	local, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	return ok && len(local) > len("agent-") && strings.HasPrefix(local, "agent-") &&
		strings.HasSuffix(domain, ".invalid") && len(domain) > len(".invalid")
}

// Field separators of the git log format: unit, record, and NUL between commits.
const (
	fieldSep = "\x1f"
	valueSep = "\x1e"
)

// loadCommits lists the commits of rng in dir, oldest first, with the paths
// each agent commit changes.
func loadCommits(dir, rng string) ([]commit, error) {
	format := strings.Join([]string{"%H", "%ae", "%ce",
		"%(trailers:key=" + agentTrailer + ",valueonly,separator=%x1e)",
		"%(trailers:key=" + approvalTrailer + ",valueonly,separator=%x1e)"}, "%x1f")
	out, err := git(dir, "log", "-z", "--topo-order", "--reverse", "--format="+format, "--end-of-options", rng, "--")
	if err != nil {
		return nil, err
	}
	var commits []commit
	for _, rec := range strings.Split(string(out), "\x00") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		f := strings.Split(rec, fieldSep)
		if len(f) != 5 {
			return nil, fmt.Errorf("git log: unexpected record %q", rec)
		}
		c := commit{hash: f[0], author: f[1], committer: f[2], agentIDs: values(f[3]), approvals: values(f[4])}
		if c.agent() {
			out, err := git(dir, "diff-tree", "-r", "-z", "--no-commit-id", "--name-only", "--no-renames", "--root", "--cc", c.hash)
			if err != nil {
				return nil, err
			}
			for _, p := range strings.Split(string(out), "\x00") {
				if p != "" {
					c.paths = append(c.paths, p)
				}
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}

// values splits the trailer values git printed, dropping empty ones.
func values(s string) []string {
	var out []string
	for _, v := range strings.Split(s, valueSep) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// git runs git in dir and returns its standard output.
func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// check returns one line per guarded path an agent commit changed: refused
// when no later owner commit approves it, approved otherwise.
func check(commits []commit, patterns []string) (refused, approved []string) {
	for i, c := range commits {
		if !c.agent() {
			continue
		}
		for _, p := range c.paths {
			pat, ok := guarded(p, patterns)
			if !ok {
				continue
			}
			line := fmt.Sprintf("%s (%s) changes guarded path %s (pattern %s)", c.short(), c.author, p, pat)
			if by, ok := approval(c, p, commits[i+1:]); ok {
				approved = append(approved, line+"; approved in "+by)
			} else {
				refused = append(refused, line)
			}
		}
	}
	return refused, approved
}

// approval returns the first owner commit in later that approves commit c's
// change to path p.
func approval(c commit, p string, later []commit) (string, bool) {
	for _, a := range later {
		if a.agent() {
			continue
		}
		for _, v := range a.approvals {
			if namesCommit(v, c.hash) || matchGuard(v, p) {
				return a.short(), true
			}
		}
	}
	return "", false
}

// namesCommit reports whether v is hash or an abbreviation of it of at least
// seven hex digits.
func namesCommit(v, hash string) bool {
	v = strings.ToLower(v)
	if len(v) < 7 || strings.Trim(v, "0123456789abcdef") != "" {
		return false
	}
	return strings.HasPrefix(strings.ToLower(hash), v)
}

// guarded returns the first pattern that matches p.
func guarded(p string, patterns []string) (string, bool) {
	for _, pat := range patterns {
		if matchGuard(pat, p) {
			return pat, true
		}
	}
	return "", false
}

// parseGuards returns the patterns of a guard list and checks their syntax.
func parseGuards(text string) ([]string, error) {
	var out []string
	for n, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, elem := range strings.Split(strings.Trim(line, "/"), "/") {
			if _, err := path.Match(elem, ""); err != nil || elem == "" {
				return nil, fmt.Errorf("line %d: bad pattern %q", n+1, line)
			}
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, errors.New("no patterns")
	}
	return out, nil
}

// matchGuard reports whether the slash-separated path p matches pattern
// pat. A pattern without a slash matches the last element of p; any other
// is anchored at the root, where ** matches any number of elements and a
// trailing slash matches everything under the directory.
func matchGuard(pat, p string) bool {
	pat = strings.TrimPrefix(pat, "/")
	if strings.HasSuffix(pat, "/") {
		pat += "**"
	}
	if !strings.Contains(pat, "/") && pat != "**" {
		ok, _ := path.Match(pat, path.Base(p))
		return ok
	}
	return matchElems(strings.Split(pat, "/"), strings.Split(p, "/"))
}

// matchElems matches path elements against pattern elements.
func matchElems(pat, p []string) bool {
	if len(pat) == 0 {
		return len(p) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(p); i++ {
			if matchElems(pat[1:], p[i:]) {
				return true
			}
		}
		return false
	}
	if len(p) == 0 {
		return false
	}
	ok, _ := path.Match(pat[0], p[0])
	return ok && matchElems(pat[1:], p[1:])
}
