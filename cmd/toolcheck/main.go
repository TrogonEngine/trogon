// Command toolcheck verifies the provenance of a Linux SDK tool bundle
// without running the tools. It reads the Go build information embedded in
// each executable and compares it with the bundle's SHA256SUMS,
// build-info.txt and versions.json:
//
//   - every listed file matches its checksum;
//   - build-info.txt is exactly the embedded build information;
//   - every tool was built by the matrix's Go toolchain from one clean Git
//     revision of github.com/trogonengine/trogon, for static linux/amd64
//     with cgo off and -trimpath;
//   - every Trogon module, and every module with a fork replacement, has
//     the version the matrix pins.
//
// Verify the bundle's checksum ID before running the toolcheck it carries.
//
//	toolcheck [-revision REV] DIR
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
)

const module = "github.com/trogonengine/trogon"

// tools are the executables of a bundle, in build-info.txt order.
var tools = []string{"assetbake", "scenefmt", "toolcheck"}

// files are the names SHA256SUMS lists, in order.
var files = slices.Concat(tools, []string{"build-info.txt", "versions.json"})

// settings are the build settings packaging/sdk-tools.sh fixes.
var settings = map[string]string{
	"-buildmode":   "exe",
	"-compiler":    "gc",
	"-trimpath":    "true",
	"CGO_ENABLED":  "0",
	"GOOS":         "linux",
	"GOARCH":       "amd64",
	"GOAMD64":      "v1",
	"vcs":          "git",
	"vcs.modified": "false",
}

var (
	revisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hexPattern      = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// matrix holds the fields of `packaging/plugins.sh matrix` that the check
// reads.
type matrix struct {
	SDK       string `json:"sdk"`
	Toolchain string `json:"toolchain"`
	Modules   []struct {
		Path    string `json:"path"`
		Version string `json:"version"`
	} `json:"modules"`
	Replacements []struct {
		Path        string `json:"path"`
		Version     string `json:"version"`
		Fork        string `json:"fork"`
		ForkVersion string `json:"forkVersion"`
	} `json:"replacements"`
}

// inspector reads a tool without executing it.
type inspector struct {
	buildInfo func(path string) (*debug.BuildInfo, error)
	static    func(path string) error
}

var native = inspector{buildInfo: buildinfo.ReadFile, static: staticELF}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, native))
}

func run(args []string, stdout, stderr io.Writer, in inspector) int {
	fs := flag.NewFlagSet("toolcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	want := fs.String("revision", "", "require this Git revision (full or a prefix of at least 7 digits)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: toolcheck [-revision REV] DIR")
		return 2
	}
	report, errs := check(fs.Arg(0), *want, in)
	if len(errs) != 0 {
		for _, err := range errs {
			fmt.Fprintln(stderr, "toolcheck:", err)
		}
		return 1
	}
	fmt.Fprint(stdout, report)
	return 0
}

// check verifies the bundle in dir and returns a report, or every problem
// it found.
func check(dir, want string, in inspector) (string, []error) {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if want != "" && !hexPattern.MatchString(want) {
		return "", []error{fmt.Errorf("-revision %q is not a hexadecimal prefix of at least 7 digits", want)}
	}

	// Checksums first: no other file is trusted before they match.
	sums, err := checksums(dir)
	if err != nil {
		return "", []error{err}
	}
	listed, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return "", []error{err}
	}
	if !bytes.Equal(listed, sums) {
		return "", []error{fmt.Errorf("SHA256SUMS does not match the bundle files")}
	}

	var m matrix
	raw, err := os.ReadFile(filepath.Join(dir, "versions.json"))
	if err == nil {
		err = json.Unmarshal(raw, &m)
	}
	if err != nil {
		return "", []error{fmt.Errorf("versions.json: %v", err)}
	}
	if m.SDK == "" || m.Toolchain == "" {
		return "", []error{fmt.Errorf("versions.json: missing sdk or toolchain")}
	}

	var text strings.Builder
	var report strings.Builder
	revision, complete := "", true
	for _, tool := range tools {
		path := filepath.Join(dir, tool)
		bi, err := in.buildInfo(path)
		if err != nil {
			fail("%s: no Go build information: %v", tool, err)
			complete = false
			continue
		}
		text.WriteString(versionM(tool, bi))
		if err := in.static(path); err != nil {
			fail("%s: %v", tool, err)
		}
		rev, problems := provenance(tool, bi, &m)
		errs = append(errs, problems...)
		switch {
		case revision == "":
			revision = rev
		case rev != revision:
			fail("%s: revision %s differs from %s", tool, rev, revision)
		}
		pinned, forks := 0, 0
		for _, d := range bi.Deps {
			if d.Replace != nil {
				forks++
			} else if strings.HasPrefix(d.Path, "github.com/trogonengine/") {
				pinned++
			}
		}
		fmt.Fprintf(&report, "%s: %s %s %s rev %s clean static %s/%s, %d deps (%d Trogon pins, %d forks)\n",
			tool, bi.GoVersion, bi.Main.Path, bi.Main.Version, rev, setting(bi, "GOOS"), setting(bi, "GOARCH"),
			len(bi.Deps), pinned, forks)
	}
	if revision != "" && want != "" && !strings.HasPrefix(revision, want) {
		fail("revision %s is not the required %s", revision, want)
	}
	if recorded, err := os.ReadFile(filepath.Join(dir, "build-info.txt")); err != nil {
		errs = append(errs, err)
	} else if complete && string(recorded) != text.String() {
		fail("build-info.txt does not match the embedded build information")
	}
	if len(errs) != 0 {
		return "", errs
	}
	fmt.Fprintf(&report, "provenance ok: %d tools, revision %s, SDK %s, %s\n", len(tools), revision, m.SDK, m.Toolchain)
	return report.String(), nil
}

// checksums returns the SHA256SUMS that sha256sum writes for the bundle's
// regular files.
func checksums(dir string) ([]byte, error) {
	var b bytes.Buffer
	for _, name := range files {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return b.Bytes(), nil
}

// provenance checks one tool's build information against the matrix and
// returns its revision.
func provenance(tool string, bi *debug.BuildInfo, m *matrix) (string, []error) {
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{tool}, args...)...))
	}
	if want := module + "/cmd/" + tool; bi.Path != want {
		fail("package %s, want %s", bi.Path, want)
	}
	if bi.Main.Path != module {
		fail("main module %s, want %s", bi.Main.Path, module)
	}
	if bi.GoVersion != m.Toolchain {
		fail("built with %s, the matrix requires %s", bi.GoVersion, m.Toolchain)
	}
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		if got := setting(bi, key); got != settings[key] {
			fail("build setting %s=%q, want %q", key, got, settings[key])
		}
	}
	rev := setting(bi, "vcs.revision")
	if !revisionPattern.MatchString(rev) {
		fail("vcs.revision %q is not a full Git commit", rev)
	} else if v := bi.Main.Version; v != m.SDK && !strings.HasSuffix(v, "-"+rev[:12]) {
		fail("module version %s matches neither SDK %s nor revision %s", v, m.SDK, rev[:12])
	}

	pins := map[string]string{}
	for _, p := range m.Modules {
		pins[p.Path] = p.Version
	}
	forks := map[string]int{}
	for i, r := range m.Replacements {
		forks[r.Path] = i
	}
	for _, d := range bi.Deps {
		if i, ok := forks[d.Path]; ok {
			r := m.Replacements[i]
			switch {
			case d.Replace == nil:
				fail("%s is not replaced by %s", d.Path, r.Fork)
			case d.Replace.Path != r.Fork || d.Replace.Version != r.ForkVersion:
				fail("%s is replaced by %s %s, the matrix pins %s %s", d.Path, d.Replace.Path, d.Replace.Version, r.Fork, r.ForkVersion)
			case r.Version != "" && d.Version != r.Version:
				fail("%s %s, the matrix replaces %s", d.Path, d.Version, r.Version)
			case d.Replace.Sum == "":
				fail("%s replacement has no module checksum", d.Path)
			}
			continue
		}
		if d.Replace != nil {
			fail("%s is replaced by %s, which the matrix does not list", d.Path, d.Replace.Path)
			continue
		}
		if d.Sum == "" {
			fail("%s %s has no module checksum", d.Path, d.Version)
		}
		if v, ok := pins[d.Path]; ok && d.Version != v {
			fail("%s %s, the matrix pins %s", d.Path, d.Version, v)
		} else if !ok && strings.HasPrefix(d.Path, "github.com/trogonengine/") {
			fail("%s %s is not in the matrix", d.Path, d.Version)
		}
	}
	return rev, errs
}

func setting(bi *debug.BuildInfo, key string) string {
	for _, s := range bi.Settings {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}

// versionM formats build information as `go version -m NAME` prints it.
func versionM(name string, bi *debug.BuildInfo) string {
	c := *bi
	c.GoVersion = ""
	mod := strings.TrimSuffix(c.String(), "\n")
	return fmt.Sprintf("%s: %s\n\t%s\n", name, bi.GoVersion, strings.ReplaceAll(mod, "\n", "\n\t"))
}

// staticELF checks that path is a linux/amd64 executable that needs no
// dynamic loader or shared library.
func staticELF(path string) error {
	f, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if f.Machine != elf.EM_X86_64 || f.Type != elf.ET_EXEC {
		return fmt.Errorf("not an amd64 executable (%v, %v)", f.Machine, f.Type)
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP || p.Type == elf.PT_DYNAMIC {
			return errors.New("dynamically linked")
		}
	}
	return nil
}
