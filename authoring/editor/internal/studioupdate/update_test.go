package studioupdate

import (
	"archive/zip"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPublishedReleases(t *testing.T) {
	const list = `[
		{"tag_name":"v0.1.0-alpha.10","prerelease":true},
		{"tag_name":"v0.1.0-alpha.9","prerelease":true},
		{"tag_name":"v0.2.0","draft":true},
		{"tag_name":"v0.2.1","prerelease":true,"draft":true},
		{"tag_name":"v0.3.0-alpha.01"},
		{"tag_name":"v0.4.0+fake"},
		{"tag_name":"v0.5.0/../../other"},
		{"tag_name":"v0.6.0-0.20260102120000-123456789abc"},
		{"tag_name":"v1.0.0"},
		{"tag_name":"v0.0.9"}
	]`
	for _, test := range []struct{ current, want string }{
		{"v0.1.0-alpha.2", "v0.1.0-alpha.10"},
		{"v0.1.0-alpha.11", "v0.1.0-alpha.11"},
		{"v0.0.8", "v0.0.9"},
		{"v0.0.9", "v0.0.9"},
	} {
		got, err := selectVersion(test.current, strings.NewReader(list))
		if err != nil || got != test.want {
			t.Errorf("%s got %q, %v", test.current, got, err)
		}
	}
	got, err := selectVersion("v0.1.0", strings.NewReader(`[{"tag_name":"v0.1.1","prerelease":true}]`))
	if err != nil || got != "v0.1.0" {
		t.Fatal("stable followed a preview", got, err)
	}
	if _, err := selectVersion("v0.1.0", strings.NewReader(`[{"tag_name":"v0.3.0"}`)); err == nil {
		t.Error("accepted partial response")
	}
}

func TestInvalidTagCannotStartInstaller(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "absent")
	for _, tag := range []string{"v0.1.0", "v0.1.1-rc.1", "v0.2.0@main", "v0.1.1/../evil", "v0.1.1\n"} {
		if Stage(context.Background(), cache, "v0.1.0", tag) == nil {
			t.Fatal(tag)
		}
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("ineligible update touched disk")
	}
}

// Build a tiny editor with real Go module metadata. Only the fixture uses
// an offline proxy, in a separate module cache.
func fixture(t *testing.T, tag string) string {
	t.Helper()
	dir := t.TempDir()
	proxy := filepath.Join(dir, "proxy")
	base := filepath.Join(proxy, module, "@v")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(base, 0700))
	mod := "module " + module + "\n\ngo 1.27\n"
	must(os.WriteFile(filepath.Join(base, "list"), []byte(tag+"\n"), 0600))
	must(os.WriteFile(filepath.Join(base, tag+".mod"), []byte(mod), 0600))
	must(os.WriteFile(filepath.Join(base, tag+".info"), []byte(fmt.Sprintf(`{"Version":%q,"Time":"2026-01-02T00:00:00Z"}`, tag)), 0600))
	f, err := os.Create(filepath.Join(base, tag+".zip"))
	must(err)
	z := zip.NewWriter(f)
	for name, data := range map[string]string{"go.mod": mod, "authoring/editor/cmd/studio/main.go": "package main\nfunc main() {}\n"} {
		w, err := z.Create(module + "@" + tag + "/" + name)
		must(err)
		_, err = w.Write([]byte(data))
		must(err)
	}
	must(z.Close())
	must(f.Close())
	path := filepath.ToSlash(proxy)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	local := url.URL{Scheme: "file", Path: path}
	cmd := exec.Command("go", "install", command+"@"+tag)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOBIN="+dir, "GOTOOLCHAIN=local", "GOSUMDB=off", "GOPRIVATE=", "GONOPROXY=none", "GOPROXY="+local.String(), "GOMODCACHE="+filepath.Join(dir, "modules"), "GOFLAGS=-modcacherw")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return filepath.Join(dir, "studio"+suffix())
}

func TestNextLaunch(t *testing.T) {
	dir := t.TempDir()
	const old, first, second = "v0.1.0-alpha.2", "v0.1.0-alpha.3", "v0.1.0-alpha.10"
	ready := func(current string) string {
		t.Helper()
		p, err := Ready(dir, current)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	path := fixture(t, first)
	if publish(dir, path, second) == nil || ready(old) != "" {
		t.Fatal("accepted a mislabelled build")
	}
	if err := publish(dir, path, first); err != nil {
		t.Fatal(err)
	}
	backup := ready(old)
	if backup == "" || ready(first) != "" {
		t.Fatal("missing update or launch loop")
	}
	if err := publish(dir, fixture(t, second), second); err != nil {
		t.Fatal(err)
	}
	newest := ready(old)
	if newest == "" || newest == backup || ready(first) != newest || ready(second) != "" {
		t.Fatal("did not choose the newest build")
	}
	// Appending a byte preserves the Go build info, but changes the digest.
	f, err := os.OpenFile(newest, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if ready(old) != backup || ready(first) != "" {
		t.Error("corrupt build selected over the last good build")
	}
}
