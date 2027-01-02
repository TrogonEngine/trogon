// Command assetcheck checks a project's asset roots without changing
// them, for tools/check.sh (docs/blueprint/15-edge-cases.md, rows "Case
// and Unicode in paths" and "A scene file or .meta is copied by hand";
// rules W12 and W13 of docs/guides/conventions.md). For each root it
// reports:
//
//   - two files or directories whose paths differ only in case, and a
//     name that is not Unicode NFC (bake.PathProblems);
//   - a source an importer claims with no .meta: the baker creates one
//     silently when it opens the root, so a missing one means a .meta
//     that was never committed;
//   - a .meta that does not parse, two .meta files with one GUID (a
//     copied .meta) and an orphaned .meta, plus missing or ambiguous
//     references from scenes, prefabs and materials.
//
// It never creates a file: it calls bake.Check, not bake.Open.
//
// The asset root of a project is its assets/ directory (blueprint §11).
// With no arguments assetcheck checks ./content/assets when it exists, so it
// passes on a tree that has none yet; named roots must exist. With -git
// it also checks every other path git tracks (and untracked, unignored
// ones) for case and NFC collisions, since a repository that holds both
// "Rock.png" and "rock.png" cannot be checked out on Windows or macOS.
//
//	go run ./tools/assetcheck              # ./content/assets, if any
//	go run ./tools/assetcheck -git         # and every path in the repository
//	go run ./tools/assetcheck game/assets  # a named root
//
// Each problem is printed as "<root>/<path>: <reason>". The exit status is
// 1 when there are problems and 2 when the check cannot run.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/internal/assetcheck"
)

// defaultRoot is the project asset root of blueprint §11.
const defaultRoot = "assets"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("assetcheck", flag.ContinueOnError)
	fl.SetOutput(stderr)
	gitPaths := fl.Bool("git", false, "also check every path in the git repository for case and NFC collisions")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: assetcheck [-git] [root ...]")
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		return 2
	}
	roots := fl.Args()
	if len(roots) == 0 {
		if fi, err := os.Stat(defaultRoot); err == nil && fi.IsDir() {
			roots = []string{defaultRoot}
		} else {
			fmt.Fprintf(stdout, "assetcheck: no %s/ directory: no asset roots to check\n", defaultRoot)
		}
	}
	problems := 0
	for _, root := range roots {
		fi, err := os.Stat(root)
		if err != nil {
			fmt.Fprintf(stderr, "assetcheck: %v\n", err)
			return 2
		}
		if !fi.IsDir() {
			fmt.Fprintf(stderr, "assetcheck: %s is not a directory\n", root)
			return 2
		}
		ps, err := assetcheck.Check(root)
		if err != nil {
			fmt.Fprintf(stderr, "assetcheck: %s: %v\n", root, err)
			return 2
		}
		for _, p := range ps {
			fmt.Fprintf(stdout, "%s: %s\n", path.Join(root, p.Path), p.Msg)
		}
		problems += len(ps)
	}
	if *gitPaths {
		ps, err := repoPaths(roots)
		if err != nil {
			fmt.Fprintf(stderr, "assetcheck: -git: %v\n", err)
			return 2
		}
		for _, p := range bake.PathProblems(ps) {
			fmt.Fprintf(stdout, "%s: %s\n", p.Path, p.Msg)
			problems++
		}
	}
	if problems > 0 {
		fmt.Fprintf(stderr, "assetcheck: %d problems\n", problems)
		return 1
	}
	return 0
}

// repoPaths lists the files of the git repository in the current
// directory: tracked ones, and untracked ones git does not ignore, as
// repository-relative slash paths, exactly as stored (no quoting). Files
// under the asset roots are left out, as the root check covers them; the
// roots themselves are listed, so "Assets/x" still collides with "assets".
func repoPaths(roots []string) ([]string, error) {
	prefix, err := git("rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	var skip []string
	for _, r := range roots {
		if !filepath.IsAbs(r) {
			skip = append(skip, path.Clean(strings.TrimSpace(prefix)+filepath.ToSlash(r))+"/")
		}
	}
	out, err := git("ls-files", "-z", "--cached", "--others", "--exclude-standard", "--full-name", ":/")
	if err != nil {
		return nil, err
	}
	var ps []string
	for _, s := range skip {
		ps = append(ps, strings.TrimSuffix(s, "/"))
	}
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" && fs.ValidPath(p) && !slices.ContainsFunc(skip, func(s string) bool { return strings.HasPrefix(p, s) }) {
			ps = append(ps, p)
		}
	}
	return ps, nil
}

// git runs git with args and returns its standard output.
func git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return "", errors.Join(err, errors.New(strings.TrimSpace(errb.String())))
	}
	return string(out), nil
}
