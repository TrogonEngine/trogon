package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sdkMod = `module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/trogonengine/trogon/mixer v0.1.0-alpha.1
	github.com/trogonengine/trogon/diagnostics v0.1.0
	github.com/trogonengine/trogon/effects v1.1.0
	github.com/trogonengine/trogon/text v0.1.0-beta.3
	github.com/trogonengine/trogon/core v0.0.0-20261213010916-26ec47ad9a0d // indirect
	github.com/gogpu/audio v0.1.0 // indirect
)

replace github.com/gogpu/audio v0.1.0 => github.com/trogonengine/audio v0.1.1-0.20261213010211-7a941c2696e0

exclude github.com/trogonengine/trogon/diagnostics v0.1.3

tool github.com/trogonengine/trogon/effects/cmd/demo
`

const sdkVersion = "v0.1.0-alpha.1"

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "VERSION"), sdkVersion+"\n")
	write(t, filepath.Join(root, "go.mod"), sdkMod)
	return root
}

func contents(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMatrix(t *testing.T) {
	root := fixture(t)
	var output bytes.Buffer
	if err := run([]string{"-root", root, "-json"}, &output, nil); err != nil {
		t.Fatal(err)
	}
	var got matrix
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.SDK != sdkVersion || got.Go != "1.27" || got.Toolchain != "go1.27.1" {
		t.Fatalf("invalid SDK identity: %+v", got)
	}
	want := []pin{
		{org + "core", "v0.0.0-20261213010916-26ec47ad9a0d", true},
		{org + "diagnostics", "v0.1.0", false},
		{org + "effects", "v1.1.0", false},
		{org + "mixer", sdkVersion, false},
		{org + "text", "v0.1.0-beta.3", false},
	}
	fork := replacement{"github.com/gogpu/audio", "v0.1.0", org + "audio", "v0.1.1-0.20261213010211-7a941c2696e0"}
	if !slices.Equal(got.Modules, want) || !slices.Equal(got.Replacements, []replacement{fork}) {
		t.Fatalf("unexpected release matrix: %s", output.String())
	}
	if contents(t, root) != sdkMod {
		t.Fatal("printing the release matrix changed SDK pins")
	}
}

func TestInvalidPins(t *testing.T) {
	root := fixture(t)
	for _, v := range []string{"", "1.0.0", "v0.1", "v0.1.0+build", "v0.0.0-20261213010916-26ec47ad9a0d"} {
		write(t, filepath.Join(root, "VERSION"), v)
		if err := run([]string{"-root", root}, io.Discard, nil); err == nil {
			t.Errorf("accepted SDK VERSION %q", v)
		}
	}
	write(t, filepath.Join(root, "VERSION"), sdkVersion)
	for _, edit := range []struct{ from, to string }{
		{"mixer " + sdkVersion, "other " + sdkVersion},
		{sdkVersion, "v0.1"},
		{sdkVersion, "v0.1.0+build"},
		{sdkVersion, "v0.0.0-20261213010916-26ec47ad9a0d"},
		{sdkVersion, sdkVersion + " // indirect"},
		{"toolchain go1.27.1", ""},
		{"github.com/gogpu/audio v0.1.0 =>", org + "effects v1.1.0 =>"},
		{org + "audio v0.1.1-0.20261213010211-7a941c2696e0", "../audio"},
		{"=> " + org + "audio", "=> " + org + "text"},
		{"github.com/gogpu/audio v0.1.0 =>", "github.com/gogpu/audio =>"},
		{"exclude", "require " + org + "mixer " + sdkVersion + "\nexclude"},
		{"exclude", "exclude " + org + "mixer " + sdkVersion + "\nexclude"},
	} {
		mod := strings.Replace(sdkMod, edit.from, edit.to, 1)
		write(t, filepath.Join(root, "go.mod"), mod)
		if err := run([]string{"-root", root}, io.Discard, nil); err == nil {
			t.Errorf("accepted %q -> %q", edit.from, edit.to)
		}
	}
}

func TestDiscoveryAndBase(t *testing.T) {
	root := fixture(t)
	base := filepath.Join(root, "before.mod")
	write(t, base, sdkMod)
	versions := map[string][]string{
		org + "mixer":       {"v0.1.0-alpha.10", "v0.1.0-alpha.2", "v0.1.0-beta.1", "v0.1.1", "v0.1.1-alpha.1"},
		org + "diagnostics": {"v0.1.0", "v0.1.2", "v0.1.3", "v0.2.0", "v0.1.9-rc.3", "v0.1.4-0.20261213010916-26ec47ad9a0d"},
		org + "effects":     {"v1.12.0", "v1.3.0", "v2.0.0", "v1.14.0+meta", "v1.13.0-alpha"},
		org + "text":        {"v0.1.0-beta.4", "v0.1.0", "v0.1.1"},
	}
	discover := func(path string) ([]string, error) {
		v, ok := versions[path]
		if !ok {
			t.Fatalf("unexpected discovery for %s", path)
		}
		return v, nil
	}
	if err := run([]string{"-root", root, "-update"}, io.Discard, discover); err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"mixer "+sdkVersion, "mixer v0.1.0-alpha.10",
		"diagnostics v0.1.0", "diagnostics v0.1.2",
		"effects v1.1.0", "effects v1.12.0",
		"text v0.1.0-beta.3", "text v0.1.0",
	).Replace(sdkMod)
	if got := contents(t, root); got != want {
		t.Fatalf("unexpected go.mod after upgrade:\n%s", got)
	}
	if err := run([]string{"-root", root, "-check-base", base}, io.Discard, nil); err != nil {
		t.Fatal(err)
	}
}

func TestNoPartialUpdate(t *testing.T) {
	root := fixture(t)
	failure := errors.New("offline")
	err := run([]string{"-root", root, "-update"}, io.Discard, func(path string) ([]string, error) {
		if path == org+"text" {
			return nil, failure
		}
		return []string{"v0.1.0-alpha.2", "v0.1.1", "v1.1.1"}, nil
	})
	if !errors.Is(err, failure) || contents(t, root) != sdkMod {
		t.Fatalf("discovery failed without preserving pins: %v", err)
	}
	if err := run([]string{"-root", root, "-update"}, io.Discard, func(string) ([]string, error) {
		return []string{"v0.0.1", "v2.0.0"}, nil
	}); err != nil || contents(t, root) != sdkMod {
		t.Fatalf("no-op update failed: %v", err)
	}
}

func TestRejectDrift(t *testing.T) {
	root := fixture(t)
	base := filepath.Join(root, "before.mod")
	write(t, base, sdkMod)
	for _, edit := range []struct{ from, to string }{
		{sdkVersion, "v0.1.0-alpha.0"},
		{sdkVersion, "v0.1.0-beta.2"},
		{sdkVersion, "v0.1.1-alpha.2"},
		{"text v0.1.0-beta.3", "text v0.1.2"},
		{"diagnostics v0.1.0", "diagnostics v0.2.0"},
		{"effects v1.1.0", "effects v1.0.0"},
		{"effects v1.1.0", "effects v1.2.0-rc.1"},
		{"core v0.0.0-20261213010916-26ec47ad9a0d", "core v0.1.0"},
		{" // indirect", ""},
		{"github.com/gogpu/audio v0.1.0", "github.com/gogpu/audio v0.1.1"},
		{"go1.27.1", "go1.27.2"},
		{"go 1.27", "go 1.27.2"},
		{"=> " + org + "audio", "=> " + org + "other"},
		{"v0.1.3", "v0.1.4"},
		{"cmd/demo", "cmd/new"},
		{"tool ", "require example.org/new v1.0.0 // indirect\ntool "},
	} {
		mod := strings.Replace(sdkMod, edit.from, edit.to, 1)
		write(t, filepath.Join(root, "go.mod"), mod)
		if err := run([]string{"-root", root, "-check-base", base}, io.Discard, nil); err == nil {
			t.Errorf("accepted %q -> %q", edit.from, edit.to)
		}
	}
}

// Exercise the actual Go command with a private, file-only module proxy.
func TestListVersions(t *testing.T) {
	const path = "example.org/fixture"
	tmp := t.TempDir()
	dir := filepath.Join(tmp, path, "@v")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	versions := []string{"v0.1.0-alpha.1", "v0.1.0-alpha.2"}
	write(t, filepath.Join(dir, "list"), strings.Join(versions, "\n")+"\n")
	for _, v := range versions {
		write(t, filepath.Join(dir, v+".mod"), "module "+path+"\n")
		write(t, filepath.Join(dir, v+".info"), fmt.Sprintf(`{"Version":%q,"Time":"2026-12-01T00:00:00Z"}`, v))
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(tmp), "/")}
	t.Setenv("GOPROXY", u.String())
	t.Setenv("GONOPROXY", "none")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GOTOOLCHAIN", "local")
	t.Chdir(t.TempDir())
	got, err := listVersions(path)
	if err != nil || !slices.Equal(got, versions) {
		t.Fatalf("versions = %v, err = %v", got, err)
	}
	if _, err := listVersions("example.org/unknown"); err == nil {
		t.Fatal("accepted missing module")
	}
}

func TestCombinedUpdateHonorsOriginalPrerelease(t *testing.T) {
	root := fixture(t)
	base := filepath.Join(root, "before.mod")
	write(t, base, sdkMod)
	stable := strings.Replace(sdkMod, sdkVersion, "v0.1.0", 1)
	write(t, filepath.Join(root, "go.mod"), stable)
	err := run([]string{"-root", root, "-update", "-check-base", base}, io.Discard, func(string) ([]string, error) {
		return []string{"v0.1.1"}, nil
	})
	if err == nil || contents(t, root) != stable {
		t.Fatalf("a prerelease advanced beyond its target: %v", err)
	}
}

func TestConcurrentEdit(t *testing.T) {
	root := fixture(t)
	edit := strings.Replace(sdkMod, "go1.27.1", "go1.27.2", 1)
	err := run([]string{"-root", root, "-update"}, io.Discard, func(path string) ([]string, error) {
		if path == org+"diagnostics" {
			write(t, filepath.Join(root, "go.mod"), edit)
		}
		return []string{"v0.1.1"}, nil
	})
	if err == nil || contents(t, root) != edit {
		t.Fatalf("concurrent go.mod edit lost: %v", err)
	}
}

func TestModulesFollowReleasePins(t *testing.T) {
	root := fixture(t)
	mod := strings.Replace(sdkMod, "require (", "require (\n\t"+org+"render v0.1.0-alpha.1\n\t"+org+"physics v0.0.0-20261213011710-1fd163b4c956", 1)
	write(t, filepath.Join(root, "go.mod"), mod)
	base := filepath.Join(root, "before.mod")
	write(t, base, mod)
	discover := func(path string) ([]string, error) {
		if path == org+"render" {
			return []string{"v0.1.0-alpha.1", "v0.1.0-alpha.2", "v0.1.0-beta.1"}, nil
		}
		if strings.HasSuffix(path, "/physics") || strings.HasSuffix(path, "/core") {
			t.Fatalf("unexpected discovery for %s", path)
		}
		return nil, nil
	}
	if err := run([]string{"-root", root, "-update", "-check-base", base}, io.Discard, discover); err != nil {
		t.Fatal(err)
	}
	if got, want := contents(t, root), strings.Replace(mod, "render v0.1.0-alpha.1", "render v0.1.0-alpha.2", 1); got != want {
		t.Fatalf("unexpected go.mod after upgrade:\n%s", got)
	}
	write(t, filepath.Join(root, "go.mod"), strings.Replace(mod, "physics v0.0.0-20261213011710-1fd163b4c956", "physics v0.1.0-alpha.1", 1))
	if err := run([]string{"-root", root, "-check-base", base}, io.Discard, nil); err == nil {
		t.Fatal("a pseudo-version pin changed without review")
	}
}
