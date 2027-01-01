package project

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Use a local platform module with a recording build script. Exercise
// module resolution, staged assets, argument boundaries and final layout
// without a phone SDK, network, compiler or signing credentials.
func TestAndroidPackaging(t *testing.T) {
	t.Setenv("CGO_ENABLED", "1") // Studio must override a parent shell.
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("mobile helper needs sh")
	}
	root, out, platform := t.TempDir(), t.TempDir(), t.TempDir()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	selected := filepath.Join(t.TempDir(), "chosen go")
	t.Setenv("REAL_GO", goTool)
	if err := os.WriteFile(selected, []byte("#!/bin/sh\nexec \"$REAL_GO\" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TROGON_GO", selected)
	t.Setenv("EXPECTED_GO", selected)
	t.Setenv("ANDROID_HOME", t.TempDir())
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("GOWORK", "off")
	const mod = "github.com/trogonengine/platform"
	writeFiles(t, root, map[string]string{
		"go.mod":                  "module example.com/test\n\ngo 1.27.0\nrequire " + mod + " v0.0.0\nreplace " + mod + " => \"" + filepath.ToSlash(platform) + "\"\n",
		"main.go":                 "package main\nfunc main(){}",
		"assets/file with spaces": "packaged",
		".author/motion.json":     "private",
	})
	writeFiles(t, platform, map[string]string{
		"go.mod": "module " + mod + "\ngo 1.27.0\n",
		"examples/android/build-apk.sh": `# trogon-mobile-nocgo-v1
set -eu
test "$TROGON_GO" = "$EXPECTED_GO"
test "$CGO_ENABLED" = 0
test -z "$ANDROID_NDK_HOME"
test "${PATH%%:*}" = "${EXPECTED_GO%/*}"
test "$1" = "."
test ! -e "$ASSETS/.author"
test ! -e "$ASSETS/main.go"
cat "$ASSETS/assets/file with spaces" > "$2"
`,
	})
	var log bytes.Buffer
	build := Build{Root: root, Program: root, Name: "First Game", Out: out, Log: &log, Target: Target{"android-arm64", "Android", "android", "arm64"}}
	dir, err := build.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), selected) || !strings.Contains(log.String(), platform) {
		t.Fatalf("missing mobile tool or platform path in %q", log.String())
	}
	contents, err := os.ReadDir(dir)
	if err != nil || len(contents) != 1 || contents[0].Name() != "First-Game.apk" {
		t.Fatal(contents, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, contents[0].Name()))
	if err != nil || string(data) != "packaged" {
		t.Fatal(string(data), err)
	}
	// A legacy launcher can override CGO_ENABLED itself. Reject it before
	// invoking any build or packaging commands.
	writeFiles(t, platform, map[string]string{
		"examples/android/build-apk.sh": "export CGO_ENABLED=1\nexit 42\n",
	})
	build.Out = t.TempDir()
	if _, err := build.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "update the game's platform module") {
		t.Fatalf("expected legacy launcher rejection, got %v", err)
	}
}
