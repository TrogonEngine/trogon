package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"debug/buildinfo"
)

const (
	rev     = "0123456789abcdef0123456789abcdef01234567"
	otherRv = "89abcdef0123456789abcdef0123456789abcdef"
)

const goodMatrix = `{
  "sdk": "v0.1.0-alpha.12",
  "go": "1.27",
  "toolchain": "go1.27.1",
  "modules": [{"path": "github.com/trogonengine/trogon/core", "version": "v0.1.0-alpha.1", "indirect": false}],
  "replacements": [{"path": "github.com/gogpu/wgpu", "version": "v0.35.6",
    "fork": "github.com/trogonengine/gpu", "forkVersion": "v0.0.0-20261214042956-d54f58316b9b"}]
}
`

// info returns the build information sdk-tools.sh produces for tool, after
// applying the replacements in edits (old, new pairs) to its text form.
func info(t *testing.T, tool string, edits ...string) *debug.BuildInfo {
	t.Helper()
	text := strings.Join([]string{
		"go\tgo1.27.1",
		"path\tgithub.com/trogonengine/trogon/cmd/" + tool,
		"mod\tgithub.com/trogonengine/trogon\tv0.1.0-alpha.12\t",
		"dep\tgithub.com/gogpu/wgpu\tv0.35.6\th1:a=",
		"=>\tgithub.com/trogonengine/gpu\tv0.0.0-20261214042956-d54f58316b9b\th1:b=",
		"dep\tgithub.com/trogonengine/trogon/core\tv0.1.0-alpha.1\th1:c=",
		"build\t-buildmode=exe",
		"build\t-compiler=gc",
		"build\t-trimpath=true",
		"build\tCGO_ENABLED=0",
		"build\tGOARCH=amd64",
		"build\tGOOS=linux",
		"build\tGOAMD64=v1",
		"build\tvcs=git",
		"build\tvcs.revision=" + rev,
		"build\tvcs.time=2026-12-14T05:09:43Z",
		"build\tvcs.modified=false",
	}, "\n") + "\n"
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(text, edits[i]) {
			t.Fatalf("edit %q matches nothing", edits[i])
		}
		text = strings.Replace(text, edits[i], edits[i+1], 1)
	}
	goLine, rest, _ := strings.Cut(text, "\n")
	bi, err := debug.ParseBuildInfo(rest)
	if err != nil {
		t.Fatal(err)
	}
	bi.GoVersion = strings.TrimPrefix(goLine, "go\t")
	return bi
}

// bundle is a fake bundle: tool files with placeholder bytes whose build
// information the test supplies.
type bundle struct {
	dir   string
	infos map[string]*debug.BuildInfo
	dyn   map[string]bool
}

func newBundle(t *testing.T) *bundle {
	b := &bundle{dir: t.TempDir(), infos: map[string]*debug.BuildInfo{}, dyn: map[string]bool{}}
	for _, tool := range tools {
		b.infos[tool] = info(t, tool)
		b.write(t, tool, "binary "+tool)
	}
	b.write(t, "versions.json", goodMatrix)
	b.seal(t)
	return b
}

func (b *bundle) write(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(b.dir, name), []byte(data), 0o755); err != nil {
		t.Fatal(err)
	}
}

// seal rewrites build-info.txt and SHA256SUMS from the current state.
func (b *bundle) seal(t *testing.T) {
	t.Helper()
	var text strings.Builder
	for _, tool := range tools {
		text.WriteString(versionM(tool, b.infos[tool]))
	}
	b.write(t, "build-info.txt", text.String())
	b.sums(t)
}

func (b *bundle) sums(t *testing.T) {
	t.Helper()
	var sums strings.Builder
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join(b.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	b.write(t, "SHA256SUMS", sums.String())
}

func (b *bundle) inspector() inspector {
	return inspector{
		buildInfo: func(path string) (*debug.BuildInfo, error) {
			if bi, ok := b.infos[filepath.Base(path)]; ok && bi != nil {
				return bi, nil
			}
			return nil, errors.New("not a Go executable")
		},
		static: func(path string) error {
			if b.dyn[filepath.Base(path)] {
				return errors.New("dynamically linked")
			}
			return nil
		},
	}
}

func (b *bundle) run(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append(args, b.dir), &stdout, &stderr, b.inspector())
	return code, stdout.String(), stderr.String()
}

func TestCleanBundle(t *testing.T) {
	b := newBundle(t)
	for _, args := range [][]string{nil, {"-revision", rev}, {"-revision", rev[:7]}} {
		code, out, errs := b.run(args...)
		if code != 0 || errs != "" {
			t.Fatalf("%v: exit %d: %s", args, code, errs)
		}
		for _, want := range []string{
			"provenance ok: 3 tools, revision " + rev + ", SDK v0.1.0-alpha.12, go1.27.1",
			"scenefmt: go1.27.1 github.com/trogonengine/trogon v0.1.0-alpha.12 rev " + rev + " clean static linux/amd64, 2 deps (1 Trogon pins, 1 forks)",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("report lacks %q:\n%s", want, out)
			}
		}
	}
}

func TestRejectedBundles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(*testing.T, *bundle)
		args  []string
		error string
	}{
		{"tampered binary", func(t *testing.T, b *bundle) { b.write(t, "scenefmt", "patched") },
			nil, "SHA256SUMS does not match"},
		{"tampered matrix", func(t *testing.T, b *bundle) { b.write(t, "versions.json", goodMatrix+" ") },
			nil, "SHA256SUMS does not match"},
		{"symlink", func(t *testing.T, b *bundle) {
			os.Remove(filepath.Join(b.dir, "scenefmt"))
			if err := os.Symlink("assetbake", filepath.Join(b.dir, "scenefmt")); err != nil {
				t.Fatal(err)
			}
		}, nil, "scenefmt is not a regular file"},
		{"missing build-info.txt entry", func(t *testing.T, b *bundle) {
			b.write(t, "build-info.txt", versionM("assetbake", b.infos["assetbake"]))
			b.sums(t)
		}, nil, "build-info.txt does not match"},
		{"not a Go binary", func(t *testing.T, b *bundle) { b.infos["scenefmt"] = nil; b.sums(t) },
			nil, "scenefmt: no Go build information"},
		{"other revision", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", rev, otherRv)
			b.seal(t)
		}, nil, "scenefmt: revision " + otherRv + " differs from " + rev},
		{"required revision", func(*testing.T, *bundle) {}, []string{"-revision", otherRv[:8]}, "is not the required 89abcdef"},
		{"short revision", func(*testing.T, *bundle) {}, []string{"-revision", "0123"}, "not a hexadecimal prefix"},
		{"dirty build", func(t *testing.T, b *bundle) {
			b.infos["assetbake"] = info(t, "assetbake", "vcs.modified=false", "vcs.modified=true", "alpha.12\t", "alpha.12+dirty\t")
			b.seal(t)
		}, nil, `assetbake: build setting vcs.modified="true", want "false"`},
		{"dirty version", func(t *testing.T, b *bundle) {
			b.infos["assetbake"] = info(t, "assetbake", "alpha.12\t", "alpha.12+dirty\t")
			b.seal(t)
		}, nil, "module version v0.1.0-alpha.12+dirty matches neither"},
		{"no VCS stamp", func(t *testing.T, b *bundle) {
			b.infos["toolcheck"] = info(t, "toolcheck", "build\tvcs.revision="+rev+"\n", "")
			b.seal(t)
		}, nil, `toolcheck: vcs.revision "" is not a full Git commit`},
		{"cgo", func(t *testing.T, b *bundle) {
			b.infos["assetbake"] = info(t, "assetbake", "CGO_ENABLED=0", "CGO_ENABLED=1")
			b.seal(t)
		}, nil, `build setting CGO_ENABLED="1"`},
		{"dynamic", func(t *testing.T, b *bundle) { b.dyn["assetbake"] = true }, nil, "assetbake: dynamically linked"},
		{"other package", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "cmd/scenefmt", "cmd/assetbake")
			b.seal(t)
		}, nil, "package github.com/trogonengine/trogon/cmd/assetbake, want"},
		{"other toolchain", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "go1.27.1", "go1.27.0")
			b.seal(t)
		}, nil, "built with go1.27.0, the matrix requires go1.27.1"},
		{"other pin", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "core\tv0.1.0-alpha.1", "core\tv0.1.0-alpha.2")
			b.seal(t)
		}, nil, "github.com/trogonengine/trogon/core v0.1.0-alpha.2, the matrix pins v0.1.0-alpha.1"},
		{"unlisted Trogon module", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "trogonengine/core", "trogonengine/extra")
			b.seal(t)
		}, nil, "github.com/trogonengine/extra v0.1.0-alpha.1 is not in the matrix"},
		{"missing fork", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "=>\tgithub.com/trogonengine/gpu\tv0.0.0-20261214042956-d54f58316b9b\th1:b=\n", "")
			b.seal(t)
		}, nil, "github.com/gogpu/wgpu is not replaced by github.com/trogonengine/gpu"},
		{"other fork", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "=>\tgithub.com/trogonengine/gpu", "=>\tgithub.com/example/gpu")
			b.seal(t)
		}, nil, "replaced by github.com/example/gpu v0.0.0-20261214042956-d54f58316b9b, the matrix pins github.com/trogonengine/gpu"},
		{"local fork", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "=>\tgithub.com/trogonengine/gpu\tv0.0.0-20261214042956-d54f58316b9b\th1:b=", "=>\t../gpu\t\t")
			b.seal(t)
		}, nil, "replaced by ../gpu , the matrix pins"},
		{"unlisted replacement", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "\th1:c=\n", "\th1:c=\n=>\tgithub.com/example/core\tv1.0.0\th1:d=\n")
			b.seal(t)
		}, nil, "github.com/trogonengine/trogon/core is replaced by github.com/example/core, which the matrix does not list"},
		{"unverified module", func(t *testing.T, b *bundle) {
			b.infos["scenefmt"] = info(t, "scenefmt", "\th1:c=", "\t")
			b.seal(t)
		}, nil, "github.com/trogonengine/trogon/core v0.1.0-alpha.1 has no module checksum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBundle(t)
			tc.edit(t, b)
			code, out, errs := b.run(tc.args...)
			if code == 0 || out != "" || !strings.Contains(errs, tc.error) {
				t.Fatalf("exit %d, stdout %q, want error %q in:\n%s", code, out, tc.error, errs)
			}
		})
	}
}

func TestUsage(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run(nil, &out, &errs, native); code != 2 || !strings.Contains(errs.String(), "usage") {
		t.Fatal(code, errs.String())
	}
	if code := run([]string{t.TempDir()}, &out, &errs, native); code != 1 {
		t.Fatal("an empty directory passed")
	}
}

// TestVersionM compares versionM with `go version -m` on the test binary.
func TestVersionM(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bi, err := buildinfo.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "version", "-m", filepath.Base(exe))
	cmd.Dir = filepath.Dir(exe)
	want, err := cmd.Output()
	if err != nil {
		t.Skip("go version -m:", err)
	}
	if got := versionM(filepath.Base(exe), bi); got != string(want) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestStaticELF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if staticELF(path) == nil {
		t.Fatal("a script passed as an executable")
	}
}
